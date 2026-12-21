package domain

import "testing"

func TestSameSource(t *testing.T) {
	gh := func(v string) MarketplaceSource { return MarketplaceSource{Type: SourceGitHub, Value: v} }
	git := func(v string) MarketplaceSource { return MarketplaceSource{Type: SourceGit, Value: v} }
	local := func(v string) MarketplaceSource { return MarketplaceSource{Type: SourceLocal, Value: v} }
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
		{"GitHub ignores letter case", gh("Acme/Plugins"), gh("acme/plugins"), true},
		{
			"refs keep letter case",
			MarketplaceSource{Type: SourceGitHub, Value: "acme/plugins", Ref: "Main"},
			MarketplaceSource{Type: SourceGitHub, Value: "acme/plugins", Ref: "main"},
			false,
		},
		{"git with and without .git", git("https://git.example.com/team/plugins.git"), git("https://git.example.com/team/plugins"), true},
		{"git with a trailing slash", git("https://git.example.com/team/plugins/"), git("https://git.example.com/team/plugins"), true},
		{"git with both", git("git@git.example.com:team/plugins.git/"), git("git@git.example.com:team/plugins"), true},
		{"git keeps letter case", git("https://git.example.com/Team/plugins"), git("https://git.example.com/team/plugins"), false},
		{"git another repository", git("https://git.example.com/team/plugins"), git("https://git.example.com/team/tools.git"), false},
		{"GitHub and its git address", gh("acme/plugins"), git("https://github.com/acme/plugins.git"), false},
		{
			"a web address keeps its spelling",
			MarketplaceSource{Type: SourceURL, Value: "https://example.com/m.json"},
			MarketplaceSource{Type: SourceURL, Value: "https://example.com/M.json"},
			false,
		},
		{"folder with a trailing slash", local("/srv/marketplace/"), local("/srv/marketplace"), true},
		{"folder spelled with a dot", local("/srv/./marketplace"), local("/srv/marketplace"), true},
		{"another folder", local("/srv/marketplace"), local("/srv/other"), false},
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
