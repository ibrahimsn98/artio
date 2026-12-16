// Package jsonedit edits JSON and JSONC documents without reformatting them.
//
// Only the bytes of the member being set or removed change. Comments, key
// order, indentation, line endings and the trailing newline of everything
// else are kept, so a diff of the file shows just the edited member. New
// members are appended as the last member of their parent object, indented
// with the unit detected from the file (two spaces, four spaces or a tab).
//
// Paths are RFC 6901 JSON pointers that address object members only; a
// pointer that steps into an array or a scalar is an error.
package jsonedit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tailscale/hujson"
)

// Doc is a parsed JSON or JSONC document that can be edited in place.
// A Doc is not safe for concurrent use.
type Doc struct {
	root   hujson.Value
	indent string // one level of indentation, detected from the input
	eol    string // line ending for inserted lines, detected from the input
}

// Parse parses a JSON or JSONC document (comments and trailing commas are
// allowed). The input slice is not retained.
func Parse(b []byte) (*Doc, error) {
	root, err := hujson.Parse(bytes.Clone(b))
	if err != nil {
		return nil, fmt.Errorf("jsonedit: %w", err)
	}
	d := &Doc{root: root, indent: detectIndent(&root), eol: "\n"}
	if i := bytes.IndexByte(b, '\n'); i > 0 && b[i-1] == '\r' {
		d.eol = "\r\n"
	}
	return d, nil
}

// Bytes returns the document, including all edits so far.
func (d *Doc) Bytes() []byte {
	return d.root.Pack()
}

// Get decodes the value at ptr into out with encoding/json. It reports false
// if the member, or one of its parents, is absent. Comments and trailing
// commas are stripped before decoding. With duplicate names the last member
// wins, as in encoding/json.
func (d *Doc) Get(ptr string, out any) (bool, error) {
	toks, err := parsePointer(ptr)
	if err != nil {
		return false, err
	}
	v := &d.root
	for i, tok := range toks {
		obj, err := asObject(v, toks[:i])
		if err != nil {
			return false, fmt.Errorf("jsonedit: get %q: %w", ptr, err)
		}
		idx := lookup(obj, tok)
		if idx < 0 {
			return false, nil
		}
		v = &obj.Members[idx].Value
	}
	if err := json.Unmarshal(standard(*v), out); err != nil {
		return false, fmt.Errorf("jsonedit: get %q: %w", ptr, err)
	}
	return true, nil
}

// Set stores v, encoded with encoding/json, at ptr. Missing parent objects
// are created. An existing member keeps its key, position and surrounding
// comments; only its value is re-rendered, and not at all if v is equal to
// the current value. A new member is appended to its parent object. The root
// pointer "" and pointers through arrays or scalars are errors. On error the
// document is unchanged.
func (d *Doc) Set(ptr string, v any) error {
	toks, err := parsePointer(ptr)
	if err != nil {
		return err
	}
	if len(toks) == 0 {
		return fmt.Errorf("jsonedit: set %q: cannot replace the document root", ptr)
	}
	cur := &d.root
	var outer *hujson.Object // the object enclosing obj, if any
	for i, tok := range toks {
		obj, err := asObject(cur, toks[:i])
		if err != nil {
			return fmt.Errorf("jsonedit: set %q: %w", ptr, err)
		}
		idx := lookup(obj, tok)
		if idx >= 0 && i < len(toks)-1 {
			outer, cur = obj, &obj.Members[idx].Value
			continue
		}
		st := styleOf(obj, outer)
		err = d.edit(obj, func() error {
			if idx >= 0 {
				return d.replace(&obj.Members[idx].Value, st, i, v)
			}
			val := v // the missing members from tok on, nested
			for j := len(toks) - 1; j > i; j-- {
				val = map[string]any{toks[j]: val}
			}
			return d.insert(obj, st, i, tok, val)
		})
		if err != nil {
			return fmt.Errorf("jsonedit: set %q: %w", ptr, err)
		}
		return nil
	}
	return nil
}

// Remove deletes the member at ptr, with its line and any comment on the
// same line; comments on lines of their own are kept. A missing member or
// parent is not an error. All members with a duplicated name are removed.
// The root pointer "" and pointers through arrays or scalars are errors. On
// error the document is unchanged.
func (d *Doc) Remove(ptr string) error {
	toks, err := parsePointer(ptr)
	if err != nil {
		return err
	}
	if len(toks) == 0 {
		return fmt.Errorf("jsonedit: remove %q: cannot remove the document root", ptr)
	}
	cur := &d.root
	for i, tok := range toks {
		obj, err := asObject(cur, toks[:i])
		if err != nil {
			return fmt.Errorf("jsonedit: remove %q: %w", ptr, err)
		}
		idx := lookup(obj, tok)
		if i == len(toks)-1 {
			if idx < 0 {
				return nil
			}
			err := d.edit(obj, func() error {
				for ; idx >= 0; idx = lookup(obj, tok) {
					d.removeMember(obj, idx, i)
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf("jsonedit: remove %q: %w", ptr, err)
			}
			return nil
		}
		if idx < 0 {
			return nil
		}
		cur = &obj.Members[idx].Value
	}
	return nil
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

// Pointer builds an RFC 6901 JSON pointer from unescaped member names,
// escaping "~" as "~0" and "/" as "~1". No tokens yields the root pointer "".
func Pointer(tokens ...string) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteByte('/')
		b.WriteString(pointerEscaper.Replace(t))
	}
	return b.String()
}

func parsePointer(ptr string) ([]string, error) {
	if ptr == "" {
		return nil, nil
	}
	if ptr[0] != '/' {
		return nil, fmt.Errorf("jsonedit: invalid pointer %q: must be empty or start with \"/\"", ptr)
	}
	if !utf8.ValidString(ptr) {
		return nil, fmt.Errorf("jsonedit: invalid pointer %q: not valid UTF-8", ptr)
	}
	toks := strings.Split(ptr[1:], "/")
	for i, t := range toks {
		if !strings.Contains(t, "~") {
			continue
		}
		for j := 0; j < len(t); j++ {
			if t[j] == '~' && (j+1 == len(t) || (t[j+1] != '0' && t[j+1] != '1')) {
				return nil, fmt.Errorf("jsonedit: invalid pointer %q: bad escape in %q", ptr, t)
			}
		}
		toks[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	return toks, nil
}

// asObject returns v as an object, or an error naming at, the path to v.
func asObject(v *hujson.Value, at []string) (*hujson.Object, error) {
	if obj, ok := v.Value.(*hujson.Object); ok {
		return obj, nil
	}
	where := "the document root"
	if len(at) > 0 {
		where = fmt.Sprintf("%q", Pointer(at...))
	}
	var kind string
	switch v.Value.Kind() {
	case '[':
		kind = "an array"
	case '"':
		kind = "a string"
	case '0':
		kind = "a number"
	case 't', 'f':
		kind = "a boolean"
	default:
		kind = "null"
	}
	return nil, fmt.Errorf("%s is %s, not an object", where, kind)
}

// lookup returns the index of the last member of obj named name, or -1.
// Names compare as encoding/json decodes them (escapes resolved, invalid
// UTF-8 replaced by U+FFFD).
func lookup(obj *hujson.Object, name string) int {
	for i := len(obj.Members) - 1; i >= 0; i-- {
		lit, ok := obj.Members[i].Name.Value.(hujson.Literal)
		if !ok {
			continue
		}
		if raw := []byte(lit); len(raw) >= 2 && bytes.IndexByte(raw, '\\') < 0 && utf8.Valid(raw) {
			if string(raw[1:len(raw)-1]) == name {
				return i
			}
		} else if lit.String() == name {
			return i
		}
	}
	return -1
}

// standard returns v as standard JSON, without comments or trailing commas.
func standard(v hujson.Value) []byte {
	c := v.Clone()
	c.BeforeExtra, c.AfterExtra = nil, nil
	c.Standardize()
	return c.Pack()
}

// style is how members are laid out in an object.
type style struct {
	multiline    bool   // one member per line
	colon, comma string // whitespace after ':' and ',' in a single-line object
}

// styleOf picks the layout for adding to obj. Non-empty objects keep their
// own layout. An empty object is expanded onto several lines, unless it
// sits in a single-line object, whose layout it then follows.
func styleOf(obj, outer *hujson.Object) style {
	if len(obj.Members) > 0 {
		if isMultiline(obj) {
			return style{multiline: true}
		}
		return inlineStyle(obj)
	}
	if outer != nil && !hasLineBreak(obj.AfterExtra) && !isMultiline(outer) {
		return inlineStyle(outer)
	}
	return style{multiline: true}
}

func isMultiline(obj *hujson.Object) bool {
	if hasLineBreak(obj.AfterExtra) {
		return true
	}
	for _, m := range obj.Members {
		if hasLineBreak(m.Name.BeforeExtra) {
			return true
		}
	}
	return false
}

// inlineStyle copies the separators of a non-empty single-line object, so
// that minified input stays minified.
func inlineStyle(obj *hujson.Object) style {
	st := style{colon: " ", comma: " "}
	last := obj.Members[len(obj.Members)-1]
	if isBlank(last.Value.BeforeExtra) {
		st.colon = string(last.Value.BeforeExtra)
	}
	switch {
	case len(obj.Members) > 1 && isBlank(last.Name.BeforeExtra):
		st.comma = string(last.Name.BeforeExtra)
	case st.colon == "":
		st.comma = ""
	}
	return st
}

// render encodes v (without HTML escaping) as the value of a member at the
// given depth: indented with the document's unit when multi-line, otherwise
// on one line with st's separators.
func (d *Doc) render(v any, depth int, st style) (hujson.Value, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if st.multiline {
		enc.SetIndent(strings.Repeat(d.indent, depth), d.indent)
	}
	if err := enc.Encode(v); err != nil {
		return hujson.Value{}, err
	}
	b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	if st.multiline && d.eol != "\n" {
		b = bytes.ReplaceAll(b, []byte("\n"), []byte(d.eol))
	}
	val, err := hujson.Parse(b)
	if err != nil {
		return hujson.Value{}, err
	}
	if !st.multiline {
		spaceOut(&val, st)
	}
	return val, nil
}

// spaceOut puts st's separators into a compactly encoded value.
func spaceOut(v *hujson.Value, st style) {
	switch c := v.Value.(type) {
	case *hujson.Object:
		for i := range c.Members {
			m := &c.Members[i]
			if i > 0 {
				m.Name.BeforeExtra = hujson.Extra(st.comma)
			}
			m.Value.BeforeExtra = hujson.Extra(st.colon)
			spaceOut(&m.Value, st)
		}
	case *hujson.Array:
		for i := range c.Elements {
			if i > 0 {
				c.Elements[i].BeforeExtra = hujson.Extra(st.comma)
			}
			spaceOut(&c.Elements[i], st)
		}
	}
}

// insert appends member name: v to obj, an object at the given depth.
func (d *Doc) insert(obj *hujson.Object, st style, depth int, name string, v any) error {
	val, err := d.render(v, depth+1, st)
	if err != nil {
		return err
	}
	key, err := d.render(name, 0, style{})
	if err != nil {
		return err
	}
	// Comments before the closing brace stay ahead of the new member; the
	// whitespace before the brace stays before the brace.
	head, tail := splitTrailingSpace(obj.AfterExtra)
	sep, colon := st.comma, st.colon
	if st.multiline {
		sep, colon = d.eol+strings.Repeat(d.indent, depth+1), " "
	} else if len(obj.Members) == 0 {
		sep = ""
	}
	m := hujson.ObjectMember{
		Name:  hujson.Value{BeforeExtra: concat(head, []byte(sep)), Value: key.Value},
		Value: hujson.Value{BeforeExtra: hujson.Extra(colon), Value: val.Value},
	}
	switch n := len(obj.Members); {
	case n == 0 && st.multiline:
		tail = []byte(d.eol + strings.Repeat(d.indent, depth))
	case n > 0 && obj.Members[n-1].Value.AfterExtra != nil:
		m.Value.AfterExtra = hujson.Extra{} // keep the object's trailing comma
	}
	obj.Members = append(obj.Members, m)
	obj.AfterExtra = tail
	return nil
}

// replace swaps the value in mv, a member of an object at the given depth,
// keeping the whitespace and comments around it.
func (d *Doc) replace(mv *hujson.Value, st style, depth int, v any) error {
	val, err := d.render(v, depth+1, st)
	if err != nil {
		return err
	}
	same, err := equalJSON(standard(*mv), standard(val))
	if err != nil {
		return err
	}
	if !same {
		mv.Value = val.Value
	}
	return nil
}

// equalJSON reports whether a and b decode to the same value, ignoring
// object key order but not number spelling.
func equalJSON(a, b []byte) (bool, error) {
	decode := func(b []byte) (any, error) {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		var v any
		err := dec.Decode(&v)
		return v, err
	}
	va, err := decode(a)
	if err != nil {
		return false, err
	}
	vb, err := decode(b)
	if err != nil {
		return false, err
	}
	return reflect.DeepEqual(va, vb), nil
}

// edit runs fn, which may change only obj, and undoes the change if fn
// fails or the document would no longer parse. Restoring obj's members and
// closing extra undoes every change insert, replace and removeMember make.
func (d *Doc) edit(obj *hujson.Object, fn func() error) error {
	saved := hujson.Object{Members: slices.Clone(obj.Members), AfterExtra: obj.AfterExtra}
	if err := fn(); err != nil {
		*obj = saved
		return err
	}
	if _, err := hujson.Parse(d.root.Pack()); err != nil {
		*obj = saved
		return fmt.Errorf("edit would make the document invalid, left unchanged: %w", err)
	}
	return nil
}

// removeMember deletes obj.Members[i], obj being an object at the given
// depth. A member on a line of its own loses that whole line (with any
// comment that follows it on the line); otherwise it is cut out together
// with one separator. The object keeps a trailing comma only if it had one.
func (d *Doc) removeMember(obj *hujson.Object, i, depth int) {
	n := len(obj.Members)
	hadTrailingComma := obj.Members[n-1].Value.AfterExtra != nil
	lead := obj.Members[i].Name.BeforeExtra
	next := obj.AfterExtra
	if i+1 < n {
		next = obj.Members[i+1].Name.BeforeExtra
	}
	var merged []byte
	lb, nb := lineBreaks(lead), lineBreaks(next)
	switch {
	case len(lb) > 0 && len(nb) > 0:
		// Keep lead up to the start of the member's line and next from the
		// line after it.
		merged = concat(lead[:lb[len(lb)-1]+1], next[nb[0]+1:])
	case i+1 < n:
		merged = concat(lead, bytes.TrimLeft(next, " \t\r\n"))
	case len(lb) > 0 && !isSpace(lead):
		// The last member shares its line with the closing brace, and
		// comments precede it on lines of their own. Keep those lines
		// whole (trimming would cut the newline ending a line comment and
		// let it swallow the brace) and put the brace on its own line.
		merged = concat(lead[:lb[len(lb)-1]+1], []byte(strings.Repeat(d.indent, depth)))
	default:
		merged = concat(bytes.TrimRight(lead, " \t\r\n"), next)
	}
	obj.Members = slices.Delete(obj.Members, i, i+1)

	if i < len(obj.Members) {
		obj.Members[i].Name.BeforeExtra = merged
		return
	}
	obj.AfterExtra = merged
	if len(obj.Members) == 0 {
		if isSpace(obj.AfterExtra) {
			obj.AfterExtra = nil // "{}"
		}
		return
	}
	last := &obj.Members[len(obj.Members)-1].Value
	switch {
	case hadTrailingComma && last.AfterExtra == nil:
		last.AfterExtra = hujson.Extra{}
	case !hadTrailingComma && last.AfterExtra != nil:
		// What sat between the new last value and its comma now sits
		// before the closing brace, and the comma goes.
		obj.AfterExtra = concat(last.AfterExtra, obj.AfterExtra)
		last.AfterExtra = nil
	}
}

// detectIndent returns one level of indentation: the leading whitespace of
// the first member or element that starts a line, divided by its nesting
// depth. It defaults to two spaces when nothing is indented.
func detectIndent(root *hujson.Value) string {
	var unit string
	var walk func(v *hujson.Value, depth int) bool
	try := func(lead hujson.Extra, depth int) bool {
		lb := lineBreaks(lead)
		if len(lb) == 0 {
			return false
		}
		ws := lead[lb[len(lb)-1]+1:]
		if len(ws) == 0 || len(ws)%depth != 0 {
			return false
		}
		if strings.Trim(string(ws), " ") != "" && strings.Trim(string(ws), "\t") != "" {
			return false
		}
		unit = string(ws[:len(ws)/depth])
		return true
	}
	walk = func(v *hujson.Value, depth int) bool {
		switch c := v.Value.(type) {
		case *hujson.Object:
			for i := range c.Members {
				if try(c.Members[i].Name.BeforeExtra, depth+1) || walk(&c.Members[i].Value, depth+1) {
					return true
				}
			}
		case *hujson.Array:
			for i := range c.Elements {
				if try(c.Elements[i].BeforeExtra, depth+1) || walk(&c.Elements[i], depth+1) {
					return true
				}
			}
		}
		return false
	}
	if walk(root, 0) {
		return unit
	}
	return "  "
}

// lineBreaks returns the offsets of the line breaks in x, a run of
// whitespace and comments, skipping newlines inside block comments.
func lineBreaks(x []byte) []int {
	var out []int
	for i := 0; i < len(x); {
		switch {
		case x[i] == '\n':
			out = append(out, i)
			i++
		case bytes.HasPrefix(x[i:], []byte("//")):
			j := bytes.IndexByte(x[i:], '\n')
			if j < 0 {
				return out
			}
			out = append(out, i+j)
			i += j + 1
		case bytes.HasPrefix(x[i:], []byte("/*")):
			j := bytes.Index(x[i+2:], []byte("*/"))
			if j < 0 {
				return out
			}
			i += 2 + j + 2
		default:
			i++
		}
	}
	return out
}

func hasLineBreak(x []byte) bool { return len(lineBreaks(x)) > 0 }

// isBlank reports whether x is only spaces and tabs (or empty).
func isBlank(x []byte) bool { return len(bytes.Trim(x, " \t")) == 0 }

// isSpace reports whether x is only whitespace (or empty).
func isSpace(x []byte) bool { return len(bytes.TrimSpace(x)) == 0 }

// splitTrailingSpace splits x before its trailing whitespace.
func splitTrailingSpace(x []byte) (head, tail []byte) {
	k := len(bytes.TrimRight(x, " \t\r\n"))
	return x[:k], x[k:]
}

// concat returns a new slice holding a then b.
func concat(a, b []byte) []byte {
	return append(append(make([]byte, 0, len(a)+len(b)), a...), b...)
}
