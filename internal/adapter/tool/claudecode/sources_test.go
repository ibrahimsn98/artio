package claudecode

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared/sharedtest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// TestClaude_MarketplaceAddSourceRules pins I2: Claude Code judges marketplace
// sources by the shared rules (ruling R31).
func TestClaude_MarketplaceAddSourceRules(t *testing.T) {
	for _, tc := range sharedtest.SourceCases() {
		t.Run(tc.Name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			_, err := a.Marketplaces().Add(context.Background(), tc.Src)
			calls := run.CallLog()
			if !tc.OK {
				if !errors.Is(err, domain.ErrInvalidArgument) || len(calls) != 0 {
					t.Fatalf("err = %v, calls = %+v; want ErrInvalidArgument and no command", err, calls)
				}
				return
			}
			if err != nil || len(calls) != 1 {
				t.Fatalf("err = %v, calls = %+v", err, calls)
			}
			if args := calls[0].Args; args[len(args)-1] != tc.Src.Value {
				t.Fatalf("argv = %q, want the source last", args)
			}
		})
	}
}

// TestClaude_MarketplaceAdd_AtRef pins how a ref reaches Claude Code: as a
// "#<ref>" suffix of the one source argument, which it reads as the branch,
// tag or commit to check out.
func TestClaude_MarketplaceAdd_AtRef(t *testing.T) {
	for _, tc := range []struct {
		src  domain.MarketplaceSource
		want string
	}{
		{domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: "v1"}, "owner/repo#v1"},
		{domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/t/p.git", Ref: "release/v1.2"}, "https://git.example.com/t/p.git#release/v1.2"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			if _, err := a.Marketplaces().Add(context.Background(), tc.src); err != nil {
				t.Fatal(err)
			}
			want := []string{"plugin", "marketplace", "add", "--scope", "user", "--", tc.want}
			if calls := run.CallLog(); len(calls) != 1 || !slices.Equal(calls[0].Args, want) {
				t.Fatalf("calls = %+v, want one: %q", calls, want)
			}
		})
	}
}

// TestClaude_MarketplaceAdd_RefusesAmbiguousRefs pins that nothing runs when
// Claude Code could read the argument another way: a "#" in a git address is
// taken as the start of a ref, with or without one given, and a "#" in a web
// address is dropped (Claude Code 2.1.355 records the address without it).
func TestClaude_MarketplaceAdd_RefusesAmbiguousRefs(t *testing.T) {
	gh := func(ref string) domain.MarketplaceSource {
		return domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: ref}
	}
	for _, tc := range []struct {
		name string
		src  domain.MarketplaceSource
		says string // in the error, when set
	}{
		{"a ref git refuses", gh("a..b"), ""},
		{"a # in the ref", gh("a#b"), ""},
		{"a # in a git address", domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/t/p.git#main"}, ""},
		{"a # in a git address with a ref", domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/t/p.git#main", Ref: "v1"}, ""},
		{"a ref on a web address", domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/marketplace.json", Ref: "v1"}, ""},
		{"a # in a web address", domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/marketplace.json#beta"},
			"Claude Code drops what follows it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			_, err := a.Marketplaces().Add(context.Background(), tc.src)
			if !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("err = %v, want ErrInvalidArgument", err)
			}
			if tc.says != "" && !strings.Contains(err.Error(), tc.says) {
				t.Errorf("err = %q, want it to say %q", err, tc.says)
			}
			if calls := run.CallLog(); len(calls) != 0 {
				t.Fatalf("calls = %+v, want none", calls)
			}
		})
	}
}

// TestClaude_MarketplaceAdd_KeepsAHashInAFolder pins that a folder may have a
// "#" in its name: Claude Code records a folder's path whole.
func TestClaude_MarketplaceAdd_KeepsAHashInAFolder(t *testing.T) {
	a, _, run := newTestAdapter(t)
	src := domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/plugins/team#2"}
	if _, err := a.Marketplaces().Add(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	want := []string{"plugin", "marketplace", "add", "--scope", "user", "--", "/plugins/team#2"}
	if calls := run.CallLog(); len(calls) != 1 || !slices.Equal(calls[0].Args, want) {
		t.Fatalf("calls = %+v, want one: %q", calls, want)
	}
}
