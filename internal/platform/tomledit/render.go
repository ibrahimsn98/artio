package tomledit

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// HeaderKey renders key parts as a dotted TOML key, as used in a [header]
// or before the '=' of a key/value pair. A part is written bare if it
// matches [A-Za-z0-9_-]+ and as a basic quoted string otherwise, so
// HeaderKey("mcp_servers", "a.b") is `mcp_servers."a.b"`.
func HeaderKey(parts ...string) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		if isBare(p) {
			out[i] = p
		} else {
			out[i] = quote(p)
		}
	}
	return strings.Join(out, ".")
}

func isBare(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isBareByte(s[i]) {
			return false
		}
	}
	return true
}

// quote renders s as a TOML basic string. Quotation marks, backslashes and
// control characters are escaped; everything else is kept as is.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// checkNames rejects names TOML cannot hold.
func checkNames(names ...string) error {
	for _, n := range names {
		if !utf8.ValidString(n) {
			return fmt.Errorf("name %q is not valid UTF-8", n)
		}
	}
	return nil
}

// renderValue renders v as a TOML value on one line: strings as basic
// strings, slices as inline arrays and maps as inline tables. Other
// scalars (booleans, numbers, date-times) are rendered by go-toml.
func renderValue(v any) (string, error) {
	if v == nil {
		return "", errors.New("nil has no TOML representation")
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return "", errors.New("nil has no TOML representation")
		}
		return renderValue(rv.Elem().Interface())
	case reflect.String:
		if !utf8.ValidString(rv.String()) {
			return "", fmt.Errorf("string %q is not valid UTF-8", rv.String())
		}
		return quote(rv.String()), nil
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return "", fmt.Errorf("byte slices (%T) are not supported: use a string or []int", v)
		}
		return renderArray(rv)
	case reflect.Map:
		m, ok := asTable(v)
		if !ok {
			return "", fmt.Errorf("unsupported map type %T: keys must be strings", v)
		}
		return renderInlineTable(m)
	}
	return renderScalar(v)
}

func renderArray(rv reflect.Value) (string, error) {
	items := make([]string, rv.Len())
	for i := range items {
		s, err := renderValue(rv.Index(i).Interface())
		if err != nil {
			return "", err
		}
		items[i] = s
	}
	return "[" + strings.Join(items, ", ") + "]", nil
}

func renderInlineTable(m map[string]any) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	items := make([]string, 0, len(m))
	for _, k := range sortedKeys(m) {
		line, err := renderKeyValue(k, m[k])
		if err != nil {
			return "", err
		}
		items = append(items, line)
	}
	return "{ " + strings.Join(items, ", ") + " }", nil
}

// renderScalar renders v with go-toml as the value of a one-key document.
func renderScalar(v any) (string, error) {
	b, err := toml.Marshal(map[string]any{"v": v})
	if err != nil {
		return "", err
	}
	s, ok := strings.CutPrefix(string(b), "v = ")
	if !ok || strings.IndexByte(s, '\n') != len(s)-1 {
		return "", fmt.Errorf("unsupported value of type %T", v)
	}
	return s[:len(s)-1], nil
}

// renderKeyValue renders `key = value`.
func renderKeyValue(key string, v any) (string, error) {
	if err := checkNames(key); err != nil {
		return "", err
	}
	s, err := renderValue(v)
	if err != nil {
		return "", fmt.Errorf("%s: %w", HeaderKey(key), err)
	}
	return HeaderKey(key) + " = " + s, nil
}

// renderTable renders [table] with v's plain keys, then each map in v as a
// subtable, all in key order.
func renderTable(table []string, v map[string]any, eol string) (string, error) {
	var b strings.Builder
	b.WriteString("[" + HeaderKey(table...) + "]" + eol)
	var subs []string
	for _, k := range sortedKeys(v) {
		if _, ok := asTable(v[k]); ok {
			subs = append(subs, k)
			continue
		}
		line, err := renderKeyValue(k, v[k])
		if err != nil {
			return "", err
		}
		b.WriteString(line + eol)
	}
	for _, k := range subs {
		if err := checkNames(k); err != nil {
			return "", err
		}
		sub, _ := asTable(v[k])
		s, err := renderTable(child(table, k), sub, eol)
		if err != nil {
			return "", err
		}
		b.WriteString(eol + s)
	}
	return b.String(), nil
}

// asTable returns v as a map[string]any if it is a map with string keys.
func asTable(v any) (map[string]any, bool) {
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	m := make(map[string]any, rv.Len())
	for it := rv.MapRange(); it.Next(); {
		m[it.Key().String()] = it.Value().Interface()
	}
	return m, true
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// child returns table extended by name, without aliasing table.
func child(table []string, name string) []string {
	return append(slices.Clip(table), name)
}
