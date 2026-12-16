package tomledit

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// block is a header and the statements up to the next header. The root
// block holds the statements before the first header and has header -1.
type block struct {
	path   []string // decoded header name; nil for the root block
	array  bool     // an [[array]] header
	header int      // statement index of the header
	end    int      // statement index of the next header, or len(stmts)
}

// index is a scanned document: its statements and the blocks they form.
type index struct {
	src    string
	eol    string
	stmts  []stmt
	blocks []block // in document order; blocks[0] is the root block
}

func newIndex(src, eol string) (*index, error) {
	stmts, err := scan(src)
	if err != nil {
		return nil, err
	}
	ix := &index{src: src, eol: eol, stmts: stmts}
	cur := block{header: -1}
	for i, s := range stmts {
		if s.kind == tableHeader || s.kind == arrayHeader {
			cur.end = i
			ix.blocks = append(ix.blocks, cur)
			cur = block{path: s.key, array: s.kind == arrayHeader, header: i}
		}
	}
	cur.end = len(stmts)
	ix.blocks = append(ix.blocks, cur)
	return ix, nil
}

// --- Finding blocks and keys --------------------------------------------------

// own returns the block whose [header] names table (the root block for an
// empty path), or nil if there is none.
func (ix *index) own(table []string) *block {
	if len(table) == 0 {
		return &ix.blocks[0]
	}
	for i, b := range ix.blocks {
		if b.header >= 0 && !b.array && slices.Equal(b.path, table) {
			return &ix.blocks[i]
		}
	}
	return nil
}

// within reports whether b is the header block of table or of a table
// below it.
func (ix *index) within(b block, table []string) bool {
	return b.header >= 0 && hasPrefix(b.path, table)
}

func (ix *index) hasBlocksWithin(table []string) bool {
	return ix.firstWithin(table).header >= 0
}

// firstWithin returns the first block within table, or the root block if
// there is none.
func (ix *index) firstWithin(table []string) block {
	for _, b := range ix.blocks {
		if ix.within(b, table) {
			return b
		}
	}
	return ix.blocks[0]
}

// childNames returns the sorted names of the subtables directly below
// table that have blocks of their own or below them.
func (ix *index) childNames(table []string) []string {
	var names []string
	for _, b := range ix.blocks {
		if len(b.path) > len(table) && ix.within(b, table) && !slices.Contains(names, b.path[len(table)]) {
			names = append(names, b.path[len(table)])
		}
	}
	sort.Strings(names)
	return names
}

// findKey returns the statement index of the line setting key directly
// in b, or -1.
func (ix *index) findKey(b *block, key string) int {
	for i := b.header + 1; i < b.end; i++ {
		if s := ix.stmts[i]; s.kind == keyValue && len(s.key) == 1 && s.key[0] == key {
			return i
		}
	}
	return -1
}

// keyLines returns the keys set by single-part key lines of b.
func (ix *index) keyLines(b *block) map[string]bool {
	keys := map[string]bool{}
	if b == nil {
		return keys
	}
	for i := b.header + 1; i < b.end; i++ {
		if s := ix.stmts[i]; s.kind == keyValue && len(s.key) == 1 {
			keys[s.key[0]] = true
		}
	}
	return keys
}

// contentEnd returns the statement index of b's last key line, or of its
// header if it has none (-1 for an empty root block).
func (ix *index) contentEnd(b block) int {
	for i := b.end - 1; i > b.header; i-- {
		if ix.stmts[i].kind == keyValue {
			return i
		}
	}
	return b.header
}

// tailEnd returns the statement index where b's own lines end: its
// contentEnd plus the comment lines right below it (no blank line
// between), such as commented-out keys. A comment run that reaches the
// next header without a blank line is that header's, so it is not
// included; nor is anything after a blank line.
func (ix *index) tailEnd(b block) int {
	last := ix.contentEnd(b)
	j := last
	for j+1 < b.end && ix.stmts[j+1].kind == commentLine {
		j++
	}
	if j+1 == b.end && b.end < len(ix.stmts) {
		return last
	}
	return j
}

// lastTailEnd returns tailEnd of the last block within table.
func (ix *index) lastTailEnd(table []string) int {
	last := -1
	for _, b := range ix.blocks {
		if ix.within(b, table) {
			last = ix.tailEnd(b)
		}
	}
	return last
}

// attachedStart returns the statement index of the first of the comment
// lines directly above b's header (no blank line between), or the header.
func (ix *index) attachedStart(b block) int {
	i := b.header
	for i > 0 && ix.stmts[i-1].kind == commentLine {
		i--
	}
	return i
}

// offset returns the byte offset of statement i, or the end of the text.
func (ix *index) offset(i int) int {
	if i < len(ix.stmts) {
		return ix.stmts[i].start
	}
	return len(ix.src)
}

// --- Layout checks ------------------------------------------------------------

// checkLayout returns ErrUnsupportedLayout if table is an array of tables,
// sits below one, or is (partly) defined by key/value lines outside its
// own blocks: dotted keys, an inline table or another value. creating
// also rejects tables whose parent is defined by dotted keys, for a table
// about to get its first header.
func (ix *index) checkLayout(table []string, creating bool) error {
	if len(table) == 0 {
		return nil
	}
	for _, b := range ix.blocks {
		if b.array && hasPrefix(table, b.path) {
			return layoutError(table, "[[%s]] is an array of tables", HeaderKey(b.path...))
		}
		if ix.within(b, table) {
			continue
		}
		for i := b.header + 1; i < b.end; i++ {
			s := ix.stmts[i]
			if s.kind != keyValue {
				continue
			}
			full := append(slices.Clip(b.path), s.key...)
			where := fmt.Sprintf("the key %s in %s", HeaderKey(s.key...), describe(b.path))
			switch {
			case hasPrefix(full, table):
				return layoutError(table, "it is defined by %s", where)
			case hasPrefix(table, full):
				return layoutError(table, "it lies inside the value of %s", where)
			case creating && definesParent(b.path, s.key, table):
				return layoutError(table, "its parent is defined by %s", where)
			}
		}
	}
	return nil
}

// definesParent reports whether the dotted key in a block at path defines
// a table that table lies within.
func definesParent(path, key, table []string) bool {
	for j := 1; j < len(key); j++ {
		if hasPrefix(table, append(slices.Clip(path), key[:j]...)) {
			return true
		}
	}
	return false
}

// definedByKeys reports whether key/value lines outside table's blocks
// define table or something in it: dotted keys reaching into it, or an
// inline table it may lie in.
func (ix *index) definedByKeys(table []string) bool {
	for _, b := range ix.blocks {
		if ix.within(b, table) {
			continue
		}
		for i := b.header + 1; i < b.end; i++ {
			s := ix.stmts[i]
			if s.kind != keyValue {
				continue
			}
			full := append(slices.Clip(b.path), s.key...)
			if hasPrefix(full, table) || (hasPrefix(table, full) && ix.src[s.valStart] == '{') {
				return true
			}
		}
	}
	return false
}

// checkReplaceable returns ErrUnsupportedLayout if ReplaceTable cannot
// map table's blocks onto v: a dotted key inside them, or an array of
// tables where v has a subtable.
func (ix *index) checkReplaceable(table []string, isSub func(string) bool) error {
	for _, b := range ix.blocks {
		if !ix.within(b, table) {
			continue
		}
		if b.array && len(b.path) == len(table)+1 && isSub(b.path[len(table)]) {
			return layoutError(table, "[[%s]] is an array of tables", HeaderKey(b.path...))
		}
		for i := b.header + 1; i < b.end; i++ {
			if s := ix.stmts[i]; s.kind == keyValue && len(s.key) > 1 {
				return layoutError(table, "%s holds the dotted key %s", describe(b.path), HeaderKey(s.key...))
			}
		}
	}
	return nil
}

func layoutError(table []string, format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrUnsupportedLayout, describe(table), fmt.Sprintf(format, args...))
}

// --- Edits --------------------------------------------------------------------
//
// Each edit returns a new text and leaves ix as it was.

// replaceValue replaces the value of key/value statement i with val,
// unless val decodes to the same value.
func (ix *index) replaceValue(i int, val string) string {
	s := ix.stmts[i]
	if sameValue(ix.src[s.valStart:s.valEnd], val) {
		return ix.src
	}
	return applySplices(ix.src, []splice{{start: s.valStart, end: s.valEnd, text: val}})
}

// keysEnd returns the byte offset where new keys of b go: after its last
// key line, or after its header.
func (ix *index) keysEnd(b *block) int {
	if i := ix.contentEnd(*b); i >= 0 {
		return ix.stmts[i].end
	}
	return 0
}

// keyText renders new key lines for b, each indented like b's last key
// line and ended by a line break.
func (ix *index) keyText(b *block, lines []string) string {
	indent := ""
	if i := ix.contentEnd(*b); i >= 0 && ix.stmts[i].kind == keyValue {
		s := ix.stmts[i]
		lead := ix.src[s.start:s.valStart]
		indent = lead[:len(lead)-len(strings.TrimLeft(lead, " \t"))]
	}
	var out strings.Builder
	for _, l := range lines {
		out.WriteString(indent + l + ix.eol)
	}
	return out.String()
}

// insertKeys adds key lines to b after its last key. Keys added to a root
// block without keys go to the top of the file, set off by a blank line
// from what follows.
func (ix *index) insertKeys(b *block, lines []string) string {
	text := ix.keyText(b, lines)
	p := ix.keysEnd(b)
	if b.header < 0 && ix.contentEnd(*b) < 0 && len(ix.stmts) > 0 && ix.stmts[0].kind != blankLine {
		text += ix.eol
	}
	return applySplices(ix.src, []splice{{start: p, end: p, text: text}})
}

// insertBlock inserts body, one or more complete table blocks, before
// statement i, with a blank line on each side unless one is already there
// or it is the start or end of the document.
func (ix *index) insertBlock(i int, body string) string {
	if i > 0 && ix.stmts[i-1].kind != blankLine {
		body = ix.eol + body
	}
	if i < len(ix.stmts) && ix.stmts[i].kind != blankLine {
		body += ix.eol
	}
	p := ix.offset(i)
	return applySplices(ix.src, []splice{{start: p, end: p, text: body}})
}

// appendBlock appends body, one or more complete table blocks, at the end
// of the document, one blank line after the last non-blank line.
func (ix *index) appendBlock(body string) string {
	i := len(ix.stmts)
	for i > 0 && ix.stmts[i-1].kind == blankLine {
		i--
	}
	if i > 0 {
		body = ix.eol + body
	}
	return ix.src[:ix.offset(i)] + body
}

// removeBlocks removes the blocks for which match is true. Each goes from
// the comment lines attached above its header to its tailEnd; what lies
// between two removed blocks goes too. Blank lines are then tidied so
// that no removal leaves a blank line doubled, a blank line at the top of
// the file, or more blank lines at its end than there were.
func (ix *index) removeBlocks(match func(block) bool) string {
	drop := make([]bool, len(ix.stmts))
	for i, b := range ix.blocks {
		if b.header < 0 || !match(b) {
			continue
		}
		to := ix.tailEnd(b)
		if i+1 < len(ix.blocks) && match(ix.blocks[i+1]) {
			to = ix.attachedStart(ix.blocks[i+1]) - 1
		}
		for j := ix.attachedStart(b); j <= to; j++ {
			drop[j] = true
		}
	}
	ix.tidyBlankLines(drop)
	var out strings.Builder
	for i, s := range ix.stmts {
		if !drop[i] {
			out.WriteString(ix.src[s.start:s.end])
		}
	}
	return out.String()
}

func (ix *index) tidyBlankLines(drop []bool) {
	blank := func(i int) bool { return ix.stmts[i].kind == blankLine }
	n := len(ix.stmts)
	trailing := 0
	for i := n - 1; i >= 0 && blank(i); i-- {
		trailing++
	}
	for i := 0; i < n; {
		if !drop[i] {
			i++
			continue
		}
		j := i
		for j < n && drop[j] {
			j++
		}
		if i == 0 || blank(i-1) {
			for ; j < n && blank(j); j++ {
				drop[j] = true
			}
		}
		i = j
	}
	var tail []int // kept blank lines at the end, last first
	for i := n - 1; i >= 0; i-- {
		if drop[i] {
			continue
		}
		if !blank(i) {
			break
		}
		tail = append(tail, i)
	}
	for _, i := range tail[min(trailing, len(tail)):] {
		drop[i] = true
	}
}

// splice replaces src[start:end] with text.
type splice struct {
	start, end int
	text       string
}

// applySplices applies non-overlapping splices to src. A pure insertion
// at the start of a replaced range goes before it.
func applySplices(src string, edits []splice) string {
	sort.SliceStable(edits, func(a, b int) bool {
		if edits[a].start != edits[b].start {
			return edits[a].start < edits[b].start
		}
		return edits[a].end < edits[b].end
	})
	var out strings.Builder
	pos := 0
	for _, e := range edits {
		out.WriteString(src[pos:e.start])
		out.WriteString(e.text)
		pos = e.end
	}
	out.WriteString(src[pos:])
	return out.String()
}

// hasPrefix reports whether path starts with prefix.
func hasPrefix(path, prefix []string) bool {
	return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
}
