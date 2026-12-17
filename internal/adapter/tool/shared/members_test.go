package shared

import (
	"testing"

	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

func TestUpdateMembers(t *testing.T) {
	in := `{
  "s": {
    // kept
    "a": 1,
    "env": {"K": "old", "L": "same"},
    "gone": true,
    "list": ["x", "y"]
  }
}
`
	want := `{
  "s": {
    // kept
    "a": 1,
    "env": {"K": "new", "L": "same", "M": "added"},
    "list": ["x", "y"],
    "z": "appended"
  }
}
`
	d, err := jsonedit.Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if _, err := d.Get(jsonedit.Pointer("s"), &stored); err != nil {
		t.Fatal(err)
	}
	err = UpdateMembers(d, []string{"s"}, stored, Object{
		{Key: "a", Val: 1},
		{Key: "env", Val: map[string]string{"K": "new", "L": "same", "M": "added"}},
		{Key: "list", Val: []string{"x", "y"}},
		{Key: "z", Val: "appended"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(d.Bytes()); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestUpdateMembers_NullReplacedWhole(t *testing.T) {
	d, err := jsonedit.Parse([]byte(`{"s": null}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdateMembers(d, []string{"s"}, nil, Object{{Key: "b", Val: 2}, {Key: "a", Val: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := string(d.Bytes()); got != `{"s": {"b": 2, "a": 1}}` {
		t.Fatalf("got %s", got)
	}
}
