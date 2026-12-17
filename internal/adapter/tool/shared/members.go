package shared

import (
	"maps"
	"slices"

	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

// UpdateMembers turns the JSON object at the pointer tokens base of d into
// want, member by member, keeping the file's layout: stored members want
// lacks are removed, members whose value is unchanged keep their bytes and
// place (comments included), and new ones are appended in want's order.
// Where both the stored and the wanted value of a member are objects, it
// recurses, so changing one env value rewrites only that value. stored is
// the object as d holds it; nil (a null in the file) replaces it whole.
func UpdateMembers(d *jsonedit.Doc, base []string, stored map[string]any, want Object) error {
	if stored == nil {
		return d.Set(jsonedit.Pointer(base...), want)
	}
	at := func(key string) []string { return append(slices.Clip(base), key) }
	keep := make(map[string]bool, len(want))
	for _, m := range want {
		keep[m.Key] = true
	}
	for _, k := range slices.Sorted(maps.Keys(stored)) {
		if !keep[k] {
			if err := d.Remove(jsonedit.Pointer(at(k)...)); err != nil {
				return err
			}
		}
	}
	for _, m := range want {
		old, had := stored[m.Key]
		if had && SameJSON(old, m.Val) {
			continue
		}
		if oldObj, ok := old.(map[string]any); ok && oldObj != nil {
			if sub, ok := asObject(m.Val); ok {
				if err := UpdateMembers(d, at(m.Key), oldObj, sub); err != nil {
					return err
				}
				continue
			}
		}
		if err := d.Set(jsonedit.Pointer(at(m.Key)...), m.Val); err != nil {
			return err
		}
	}
	return nil
}

// asObject returns v as an Object when it is a JSON object: an Object as
// it is, a map with its members in key order (how encoding/json writes it).
func asObject(v any) (Object, bool) {
	switch x := v.(type) {
	case Object:
		return x, true
	case map[string]any:
		o := make(Object, 0, len(x))
		for _, k := range slices.Sorted(maps.Keys(x)) {
			o = append(o, Member{Key: k, Val: x[k]})
		}
		return o, true
	case map[string]string:
		o := make(Object, 0, len(x))
		for _, k := range slices.Sorted(maps.Keys(x)) {
			o = append(o, Member{Key: k, Val: x[k]})
		}
		return o, true
	}
	return nil, false
}
