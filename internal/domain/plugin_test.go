package domain

import "testing"

func TestSplitPluginID(t *testing.T) {
	cases := []struct{ id, name, mkt string }{
		{"a@b", "a", "b"},
		{"@scope/x@mkt", "@scope/x", "mkt"},
		{"x@y@z", "x@y", "z"},
		{"plain", "plain", ""},
		{"@scope/x", "@scope/x", ""},
		{"a@", "a", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		name, mkt := SplitPluginID(tc.id)
		if name != tc.name || mkt != tc.mkt {
			t.Errorf("SplitPluginID(%q) = (%q, %q), want (%q, %q)", tc.id, name, mkt, tc.name, tc.mkt)
		}
	}
}
