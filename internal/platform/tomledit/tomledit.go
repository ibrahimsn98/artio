// Package tomledit edits TOML documents in place, keeping comments, key
// order and formatting, so that a diff of the file shows only what changed.
//
// # Line and block model
//
// A document is read as a list of statements. A statement is one line (a
// blank line, a comment, a [table] or [[array]] header) or, for a key/value
// pair, the lines its value spans: multi-line strings, arrays and inline
// tables are scanned lexically, so a "[x]" line inside them is never taken
// for a header.
//
// A block is a header and the statements up to the next header; the root
// block holds the statements before the first header. A table is the block
// whose header names it, and its subtables are the blocks whose headers
// extend that name, wherever they appear. Header names are compared after
// decoding, so [plugins."a@b"] and [ plugins . 'a@b' ] are the same table.
//
// Edits work on whole statements and value spans:
//   - SetKey replaces the value of a key in place, keeping the key's
//     spelling and any comment after the value, or adds a line after the
//     table's last key.
//   - ReplaceTable makes a table and its subtables equal to a map with the
//     smallest change: lines whose value is unchanged stay byte-identical.
//   - RemoveTable deletes a table's blocks: for each, the comment lines
//     directly above its header (no blank line between), the header, and
//     its key/value lines with the comments between them. Comments after a
//     block's last key are free-standing and stay (commented-out keys,
//     section dividers, modelines), as do blank lines, tidied so that none
//     is doubled where two regions meet.
//
// Comments and blank lines elsewhere are never touched. New lines use the
// document's line ending (LF or CRLF), and a missing final newline stays
// missing.
//
// Only tables defined by a [header] can be edited. A table defined by dotted
// keys (`foo.command = "x"`) or an inline table (`foo = { ... }`) gives
// ErrUnsupportedLayout, as does an array of tables; tomledit never adds a
// second definition next to them.
//
// Every edit re-validates the whole document with go-toml/v2. An edit that
// would leave it invalid is undone and reported, so a Doc always holds a
// valid document.
package tomledit

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// ErrUnsupportedLayout reports a table that cannot be edited through
// [header] blocks: one defined by dotted keys or an inline table, one
// nested inside such a value or an array of tables, a path that names a
// key, or (for ReplaceTable) a table that holds dotted keys itself.
var ErrUnsupportedLayout = errors.New("unsupported TOML layout")

// Doc is a parsed TOML document that can be edited in place. Tables are
// addressed by their decoded key parts, e.g. []string{"plugins", "a@b"}; a
// nil or empty path is the root table, the keys before the first header.
// A Doc is not safe for concurrent use.
type Doc struct {
	text         string // the document; ends with a line break unless empty
	eol          string // line ending for new lines, detected from the input
	finalNewline bool   // whether the input ended with a line break (or was empty)
}

// Parse parses a TOML document after validating it with go-toml/v2. The
// input slice is not retained.
func Parse(b []byte) (*Doc, error) {
	if err := validate(b); err != nil {
		return nil, fmt.Errorf("tomledit: %w", err)
	}
	d := &Doc{text: string(b), eol: "\n", finalNewline: true}
	if i := strings.IndexByte(d.text, '\n'); i > 0 && d.text[i-1] == '\r' {
		d.eol = "\r\n"
	}
	if d.text != "" && !strings.HasSuffix(d.text, "\n") {
		// Work on whole lines; output strips the line break again.
		d.finalNewline = false
		d.text += d.eol
	}
	if _, err := scan(d.text); err != nil {
		return nil, fmt.Errorf("tomledit: %w", err)
	}
	return d, nil
}

// Bytes returns the document with all edits so far, after checking once
// more that go-toml/v2 accepts it.
func (d *Doc) Bytes() ([]byte, error) {
	out := []byte(d.output(d.text))
	if err := validate(out); err != nil {
		return nil, fmt.Errorf("tomledit: document is no longer valid: %w", err)
	}
	return out, nil
}

// SetKey sets key to v in the table. An existing key keeps its line: only
// its value is replaced (and not at all if v equals it), keeping any
// comment after it. A new key is added after the table's last key, so
// before its subtables. A missing table is appended at the end of the
// document. v is a string, bool, number or date-time, or a slice, written
// as an inline array whose elements are such values, slices or maps
// (written as inline tables). A map value is rejected (use ReplaceTable),
// as are nil and byte slices. On error the document is unchanged.
func (d *Doc) SetKey(table []string, key string, v any) error {
	op := "set " + HeaderKey(key) + " in " + describe(table)
	if err := checkNames(append(table[:len(table):len(table)], key)...); err != nil {
		return fmt.Errorf("tomledit: %s: %w", op, err)
	}
	if _, ok := asTable(v); ok {
		return fmt.Errorf("tomledit: %s: map values are not supported, use ReplaceTable", op)
	}
	val, err := renderValue(v)
	if err != nil {
		return fmt.Errorf("tomledit: %s: %w", op, err)
	}
	return d.apply(op, func(text string) (string, error) {
		ix, err := newIndex(text, d.eol)
		if err != nil {
			return "", err
		}
		b := ix.own(table)
		if err := ix.checkLayout(table, b == nil); err != nil {
			return "", err
		}
		line := HeaderKey(key) + " = " + val
		if b == nil {
			return ix.appendBlock(tableHeaderLine(table, d.eol) + line + d.eol), nil
		}
		if i := ix.findKey(b, key); i >= 0 {
			return ix.replaceValue(i, val), nil
		}
		return ix.insertKeys(b, []string{line}), nil
	})
}

// ReplaceTable makes the table and its subtables equal to v, changing as
// little as possible. A map in v is a subtable ([table.name]), unless the
// table already has a single-part `name = ...` key line, whatever its
// value: then the map is written inline on that line, as { k = v }. Other
// values are keys. For each key line of the table: a key missing from v is
// removed (blank lines are tidied as in RemoveTable), an equal value is
// kept byte for byte (comments included), and a changed value is replaced
// in place. New keys are added after the last remaining key, in key
// order. Subtables are handled the same way, recursively; those not in v
// are removed as RemoveTable does, and new ones are added after the last
// key of the table's last block. A missing table is appended at the end
// of the document. The root table cannot be replaced. On error the
// document is unchanged.
func (d *Doc) ReplaceTable(table []string, v map[string]any) error {
	op := "replace " + describe(table)
	if len(table) == 0 {
		return fmt.Errorf("tomledit: %s: cannot replace the root table", op)
	}
	if err := checkNames(table...); err != nil {
		return fmt.Errorf("tomledit: %s: %w", op, err)
	}
	if err := checkTable(v); err != nil {
		return fmt.Errorf("tomledit: %s: %w", op, err)
	}
	return d.apply(op, func(text string) (string, error) {
		return syncTable(text, d.eol, table, v)
	})
}

// RemoveTable removes the table and all its subtables: for each block, the
// comment lines directly above its header, the header, and its key/value
// lines with the comments between them. Comments after a block's last key
// and blank lines stay, without doubling a blank line where two regions
// meet. A missing table is not an error, even under a parent defined
// inline. A table that exists without a [header] of its own (defined by
// dotted keys or an inline table), or a path naming a key, gives
// ErrUnsupportedLayout. The root table cannot be removed. On error the
// document is unchanged.
func (d *Doc) RemoveTable(table []string) error {
	op := "remove " + describe(table)
	if len(table) == 0 {
		return fmt.Errorf("tomledit: %s: cannot remove the root table", op)
	}
	if err := checkNames(table...); err != nil {
		return fmt.Errorf("tomledit: %s: %w", op, err)
	}
	return d.apply(op, func(text string) (string, error) {
		ix, err := newIndex(text, d.eol)
		if err != nil {
			return "", err
		}
		if !ix.hasBlocksWithin(table) {
			if !pathExists(text, table) {
				return text, nil
			}
			if err := ix.checkLayout(table, false); err != nil {
				return "", err
			}
			return "", layoutError(table, "it is not defined by a [header]")
		}
		if err := ix.checkLayout(table, false); err != nil {
			return "", err
		}
		return ix.removeBlocks(func(b block) bool { return ix.within(b, table) }), nil
	})
}

// apply replaces the document with edit's result if go-toml/v2 accepts it.
// On any error the document keeps its previous content.
func (d *Doc) apply(op string, edit func(text string) (string, error)) error {
	text, err := edit(d.text)
	if err != nil {
		return fmt.Errorf("tomledit: %s: %w", op, err)
	}
	if err := validate([]byte(d.output(text))); err != nil {
		return fmt.Errorf("tomledit: %s would make the document invalid, left unchanged: %w", op, err)
	}
	if _, err := scan(text); err != nil {
		return fmt.Errorf("tomledit: %s produced a document it cannot read back, left unchanged: %w", op, err)
	}
	d.text = text
	return nil
}

// output is text as Bytes returns it: without the final line break if the
// input had none.
func (d *Doc) output(text string) string {
	if d.finalNewline {
		return text
	}
	if t, ok := strings.CutSuffix(text, "\r\n"); ok {
		return t
	}
	return strings.TrimSuffix(text, "\n")
}

// pathExists reports whether the decoded document has a value at path.
func pathExists(text string, path []string) bool {
	var cur any
	if err := toml.Unmarshal([]byte(text), &cur); err != nil {
		return false
	}
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		if cur, ok = m[p]; !ok {
			return false
		}
	}
	return true
}

func validate(b []byte) error {
	var m map[string]any
	return toml.Unmarshal(b, &m)
}

func describe(table []string) string {
	if len(table) == 0 {
		return "the root table"
	}
	return "[" + HeaderKey(table...) + "]"
}

func tableHeaderLine(table []string, eol string) string {
	return "[" + HeaderKey(table...) + "]" + eol
}

// checkTable checks that every name and value in v can be written.
func checkTable(v map[string]any) error {
	for k, x := range v {
		if err := checkNames(k); err != nil {
			return err
		}
		if sub, ok := asTable(x); ok {
			if err := checkTable(sub); err != nil {
				return err
			}
			continue
		}
		if _, err := renderKeyValue(k, x); err != nil {
			return err
		}
	}
	return nil
}

// syncTable is ReplaceTable on text. Each step re-indexes the document, so
// steps never work on stale offsets.
func syncTable(text, eol string, table []string, v map[string]any) (string, error) {
	ix, err := newIndex(text, eol)
	if err != nil {
		return "", err
	}
	own := ix.own(table)
	if err := ix.checkLayout(table, own == nil); err != nil {
		return "", err
	}
	keyed := ix.keyLines(own) // maps for these keys are written inline
	isSub := func(name string) bool {
		_, ok := asTable(v[name])
		return ok && !keyed[name]
	}
	if err := ix.checkReplaceable(table, isSub); err != nil {
		return "", err
	}
	// 1. Remove the subtables that v does not have as a map.
	text = ix.removeBlocks(func(b block) bool {
		return len(b.path) > len(table) && ix.within(b, table) && !isSub(b.path[len(table)])
	})
	if ix, err = newIndex(text, eol); err != nil {
		return "", err
	}
	if !ix.hasBlocksWithin(table) {
		body, err := renderTable(table, v, eol)
		if err != nil {
			return "", err
		}
		return ix.appendBlock(body), nil
	}
	// 2. Bring the table's own key lines in line with v.
	if text, err = ix.syncKeys(table, v, isSub); err != nil {
		return "", err
	}
	// 3. Recurse into the subtables that stay.
	if ix, err = newIndex(text, eol); err != nil {
		return "", err
	}
	for _, name := range ix.childNames(table) {
		sub, _ := asTable(v[name])
		if text, err = syncTable(text, eol, child(table, name), sub); err != nil {
			return "", err
		}
	}
	// 4. Append the new subtables after the table's last block.
	if ix, err = newIndex(text, eol); err != nil {
		return "", err
	}
	var fresh []string
	for _, name := range sortedKeys(v) {
		if !isSub(name) || ix.hasBlocksWithin(child(table, name)) {
			continue
		}
		sub, _ := asTable(v[name])
		body, err := renderTable(child(table, name), sub, eol)
		if err != nil {
			return "", err
		}
		fresh = append(fresh, body)
	}
	if len(fresh) == 0 {
		return text, nil
	}
	return ix.insertBlock(ix.lastContent(table)+1, strings.Join(fresh, eol)), nil
}

// syncKeys updates the key lines of table to match the non-table entries
// of v: lines of keys missing from v go (blank lines tidied), changed
// values are replaced, and new keys are added after the last key that
// stays.
func (ix *index) syncKeys(table []string, v map[string]any, isSub func(string) bool) (string, error) {
	own := ix.own(table)
	var lines []string // new keys
	for _, k := range sortedKeys(v) {
		if isSub(k) || (own != nil && ix.findKey(own, k) >= 0) {
			continue
		}
		line, err := renderKeyValue(k, v[k])
		if err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	if own == nil {
		// The table exists only through its subtables. Plain keys need a
		// header, placed before the first subtable.
		if len(lines) == 0 {
			return ix.src, nil
		}
		body := tableHeaderLine(table, ix.eol) + strings.Join(lines, ix.eol) + ix.eol
		return ix.insertBlock(ix.attachedStart(ix.firstWithin(table)), body), nil
	}
	var edits []splice
	drop := make([]bool, len(ix.stmts))
	lastKept := own.header
	for i := own.header + 1; i < own.end; i++ {
		s := ix.stmts[i]
		if s.kind != keyValue {
			continue
		}
		x, ok := v[s.key[0]]
		if !ok {
			drop[i] = true
			continue
		}
		lastKept = i
		val, err := renderValue(x)
		if err != nil {
			return "", err
		}
		if !sameValue(ix.src[s.valStart:s.valEnd], val) {
			edits = append(edits, splice{start: s.valStart, end: s.valEnd, text: val})
		}
	}
	ix.tidyBlankLines(drop)
	for i, dropped := range drop {
		if dropped {
			edits = append(edits, splice{start: ix.stmts[i].start, end: ix.stmts[i].end})
		}
	}
	if len(lines) > 0 {
		p := ix.stmts[lastKept].end
		edits = append(edits, splice{start: p, end: p, text: ix.keyText(own, lines)})
	}
	return applySplices(ix.src, edits), nil
}

// sameValue reports whether two rendered values decode to the same value.
func sameValue(a, b string) bool {
	if a == b {
		return true
	}
	da, errA := decodeValue(a)
	db, errB := decodeValue(b)
	return errA == nil && errB == nil && reflect.DeepEqual(da, db)
}

func decodeValue(raw string) (any, error) {
	var m map[string]any
	if err := toml.Unmarshal([]byte("v = "+raw), &m); err != nil {
		return nil, err
	}
	return m["v"], nil
}
