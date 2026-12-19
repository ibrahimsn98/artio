package cli

import (
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestInferSourceType(t *testing.T) {
	t.Parallel()
	cases := []struct {
		arg  string
		want domain.SourceType
	}{
		{"./mkt", domain.SourceLocal},
		{"../mkt", domain.SourceLocal},
		{"/Users/me/mkt", domain.SourceLocal},
		{"~/mkt", domain.SourceLocal},
		{".", domain.SourceLocal},
		{"..", domain.SourceLocal},
		{"~", domain.SourceLocal},
		{"./marketplace.json", domain.SourceLocal},
		{"git@github.com:owner/repo.git", domain.SourceGit},
		{"ssh://git@example.com/owner/repo.git", domain.SourceGit},
		{"owner/repo", domain.SourceGitHub},
		{"owner/repo.json", domain.SourceGitHub},
		{"https://example.com/marketplace.json", domain.SourceURL},
		{"http://example.com/marketplace.json", domain.SourceURL},
		// A link to anything but a JSON file is taken for a repository.
		{"https://github.com/owner/repo", domain.SourceGit},
		{"https://github.com/owner/plugins-json", domain.SourceGit},
		{"https://example.com/owner/repo.git", domain.SourceGit},
		{"ssh://git@example.com/marketplace.json", domain.SourceGit},
		// Nothing fits: the command asks for --type.
		{"", ""},
		{"plain-word", ""},
		{"a/b/c", ""},
		{"github.com/owner/repo", ""},
		{"ftp://example.com/marketplace.json", ""},
		{"https://", ""},
		{".hidden", ""},
		{"~user/mkt", ""},
	}
	for _, tc := range cases {
		t.Run(tc.arg, func(t *testing.T) {
			t.Parallel()
			if got := inferSourceType(tc.arg); got != tc.want {
				t.Errorf("inferSourceType(%q) = %q, want %q", tc.arg, got, tc.want)
			}
		})
	}
}
