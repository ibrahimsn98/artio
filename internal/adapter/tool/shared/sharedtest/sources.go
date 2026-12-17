package sharedtest

import "github.com/ibrahimsn98/artio/internal/domain"

// SourceCase is a marketplace source and whether every adapter's
// "marketplace add" accepts it.
type SourceCase struct {
	Name string
	Src  domain.MarketplaceSource
	OK   bool
}

// SourceCases are the marketplace sources every adapter must judge alike
// (ruling R31): a local path may hold spaces, any other value may not, and
// no value may be empty, start with "-", or hold a control character or
// invalid UTF-8.
func SourceCases() []SourceCase {
	local := func(v string) domain.MarketplaceSource {
		return domain.MarketplaceSource{Type: domain.SourceLocal, Value: v}
	}
	git := func(v string) domain.MarketplaceSource {
		return domain.MarketplaceSource{Type: domain.SourceGit, Value: v}
	}
	return []SourceCase{
		{"github", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"}, true},
		{"git url", git("https://git.example.com/t/p.git"), true},
		{"url", domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/marketplace.json"}, true},
		{"local path", local("/srv/plugins"), true},
		{"local path with a space", local("/Users/me/My Plugins"), true},
		{"local path with a no-break space", local("/srv/my\u00a0plugins"), true},
		{"local path with non-ASCII", local("/srv/plügins"), true},

		{"empty github", domain.MarketplaceSource{Type: domain.SourceGitHub}, false},
		{"empty local", local(""), false},
		{"option-like git", git("--upload-pack=x"), false},
		{"relative local", local("rel/path"), false},
		{"space in git url", git("https://git.example.com/a b.git"), false},
		{"space in url", domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/a b.json"}, false},
		{"escape in git url", git("https://git.example.com/a\x1b[2J.git"), false},
		{"tab in local path", local("/srv/a\tb"), false},
		{"newline in local path", local("/srv/a\nb"), false},
		{"NUL in local path", local("/srv/a\x00b"), false},
		{"DEL in local path", local("/srv/a\x7fb"), false},
		{"C1 control in local path", local("/srv/a\u0085b"), false},
		{"escape in local path", local("/srv/a\x1b]0;x\x07b"), false},
		{"invalid UTF-8 local path", local("/srv/a\xffb"), false},
	}
}
