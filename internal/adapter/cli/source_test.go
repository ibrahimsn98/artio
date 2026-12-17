package cli

import (
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestInferSourceType(t *testing.T) {
	t.Parallel()
	// Learning pause 3: until inferSourceType is implemented the suite stays
	// green for everyone else; implement it and these cases run.
	if inferSourceType("./x") == "" {
		t.Skip("inferSourceType not implemented yet (learning pause 3)")
	}
	cases := []struct {
		arg  string
		want domain.SourceType
	}{
		{"./mkt", domain.SourceLocal},
		{"../mkt", domain.SourceLocal},
		{"/Users/me/mkt", domain.SourceLocal},
		{"~/mkt", domain.SourceLocal},
		{"git@github.com:owner/repo.git", domain.SourceGit},
		{"ssh://git@example.com/owner/repo.git", domain.SourceGit},
		{"owner/repo", domain.SourceGitHub},
		{"https://example.com/marketplace.json", domain.SourceURL},
		// TODO(you): one case per decision you made in source.go, e.g.
		// {"https://github.com/owner/repo", domain.SourceGit},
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
