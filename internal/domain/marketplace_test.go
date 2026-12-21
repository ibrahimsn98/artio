package domain

import "testing"

func TestSameSource(t *testing.T) {
	gh := func(v string) MarketplaceSource { return MarketplaceSource{Type: SourceGitHub, Value: v} }
	tests := []struct {
		name string
		a, b MarketplaceSource
		want bool
	}{
		{"same repository", gh("acme/plugins"), gh("acme/plugins"), true},
		{"another repository", gh("acme/plugins"), gh("acme/tools"), false},
		{"another owner", gh("acme/plugins"), gh("other/plugins"), false},
		{
			"another ref",
			MarketplaceSource{Type: SourceGitHub, Value: "acme/plugins", Ref: "v1"},
			MarketplaceSource{Type: SourceGitHub, Value: "acme/plugins", Ref: "v2"},
			false,
		},
		{
			"a git repository and a file at one URL",
			MarketplaceSource{Type: SourceGit, Value: "https://example.com/m.json"},
			MarketplaceSource{Type: SourceURL, Value: "https://example.com/m.json"},
			false,
		},
		{
			"same folder",
			MarketplaceSource{Type: SourceLocal, Value: "/srv/marketplace"},
			MarketplaceSource{Type: SourceLocal, Value: "/srv/marketplace"},
			true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameSource(tc.a, tc.b); got != tc.want {
				t.Errorf("SameSource(%+v, %+v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
			if got := SameSource(tc.b, tc.a); got != tc.want {
				t.Errorf("SameSource(%+v, %+v) = %v, want %v (not symmetric)", tc.b, tc.a, got, tc.want)
			}
		})
	}
}
