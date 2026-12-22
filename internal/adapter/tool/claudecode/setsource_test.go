package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

const movedURL = "https://github.com/owner/m1-moved.git"

var moved = domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1-moved"}

// newSetSourceAdapter is newTestAdapter with a remote whose catalogs at
// owner/m1-moved and owner/renamed are named m1 and renamed.
func newSetSourceAdapter(t *testing.T, responses ...execxtest.FakeResponse) (*Adapter, string, *execxtest.Fake, *fakeRemote) {
	t.Helper()
	home := copyHome(t)
	run := &execxtest.Fake{Responses: responses}
	rem := &fakeRemote{files: map[string]string{
		movedURL + "##" + manifestRel:                                   `{"name":"m1","plugins":[]}`,
		movedURL + "#v2#" + manifestRel:                                 `{"name":"m1","plugins":[]}`,
		"https://github.com/owner/renamed.git##" + manifestRel:          `{"name":"renamed","plugins":[]}`,
		"https://github.com/owner/renamed.git#beta#" + manifestRel:      `{"name":"renamed","plugins":[]}`,
		"https://github.com/owner/nameless.git#beta#" + manifestRel:     `{"plugins":[]}`,
		"https://git.example.com/team/moved.git##" + manifestRel:        `{"name":"team","plugins":[]}`,
		"https://github.com/owner/m2-moved.git##" + manifestRel:         `{"name":"m2","plugins":[]}`,
		"https://github.com/owner/without-settings.git##" + manifestRel: `{"name":"m2","plugins":[]}`,
	}}
	o := testOptions(t, home, run)
	o.Remote = rem
	return New(o), home, run, rem
}

func readSettings(t *testing.T, home string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json")) //nolint:gosec // G304: a test file under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestClaude_SetSource_DropsTheSettingsEntryThenAdds(t *testing.T) {
	a, home, run, _ := newSetSourceAdapter(t)
	before := decodeJSON(t, readSettings(t, home))

	res, err := a.Marketplaces().SetSource(context.Background(), "m1", moved)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"plugin", "marketplace", "add", "--scope", "user", "--", "owner/m1-moved"}
	if calls := run.CallLog(); len(calls) != 1 || !slices.Equal(calls[0].Args, want) {
		t.Fatalf("calls = %+v, want one: %q", calls, want)
	}
	if len(res.Commands) != 1 || res.Commands[0][len(res.Commands[0])-1] != "owner/m1-moved" {
		t.Errorf("commands = %q", res.Commands)
	}
	if res.File != filepath.Join(home, ".claude", "settings.json") {
		t.Errorf("file = %q, want settings.json", res.File)
	}
	// Only m1's entry is gone: Claude Code writes the new one itself.
	after := decodeJSON(t, readSettings(t, home))
	delete(before["extraKnownMarketplaces"].(map[string]any), "m1")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("settings = %v, want %v", after, before)
	}
	// m1 has auto-update on, which Claude Code turns off when it re-points.
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "Auto-update is now off for m1") {
		t.Errorf("notes = %q, want one about auto-update", res.Notes)
	}
}

// TestClaude_SetSource_MovesToARef pins a move to a branch, tag or commit:
// the name is checked at that ref, and the ref rides on the source argument.
func TestClaude_SetSource_MovesToARef(t *testing.T) {
	a, home, run, rem := newSetSourceAdapter(t)
	before := decodeJSON(t, readSettings(t, home))

	src := domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1-moved", Ref: "v2"}
	if _, err := a.Marketplaces().SetSource(context.Background(), "m1", src); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rem.calls, "fetch "+movedURL+"#v2#"+manifestRel) {
		t.Errorf("remote calls = %q, want the catalog read at v2", rem.calls)
	}
	want := []string{"plugin", "marketplace", "add", "--scope", "user", "--", "owner/m1-moved#v2"}
	if calls := run.CallLog(); len(calls) != 1 || !slices.Equal(calls[0].Args, want) {
		t.Fatalf("calls = %+v, want one: %q", calls, want)
	}
	after := decodeJSON(t, readSettings(t, home))
	delete(before["extraKnownMarketplaces"].(map[string]any), "m1")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("settings = %v, want %v", after, before)
	}
}

func TestClaude_SetSource_WithoutSettingsEntryOnlyAdds(t *testing.T) {
	a, home, run, _ := newSetSourceAdapter(t)
	writeFile(t, filepath.Join(home, ".claude", "plugins", "known_marketplaces.json"), `{
  "m2": {"source": {"source": "github", "repo": "owner/m2"}, "installLocation": "/x", "autoUpdate": false}
}`)
	before := readSettings(t, home)

	res, err := a.Marketplaces().SetSource(context.Background(), "m2", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m2-moved"})
	if err != nil {
		t.Fatal(err)
	}
	if calls := run.CallLog(); len(calls) != 1 {
		t.Fatalf("calls = %+v, want only the add", calls)
	}
	if after := readSettings(t, home); after != before {
		t.Errorf("settings.json changed:\n%s", after)
	}
	if res.File != "" || len(res.Notes) != 0 {
		t.Errorf("file = %q, notes = %q; want neither", res.File, res.Notes)
	}
}

func TestClaude_SetSource_WithoutSettingsFile(t *testing.T) {
	a, home, run, _ := newSetSourceAdapter(t)
	if err := os.Remove(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, ".claude", "plugins", "known_marketplaces.json"), `{
  "m2": {"source": {"source": "github", "repo": "owner/m2"}}
}`)
	if _, err := a.Marketplaces().SetSource(context.Background(), "m2", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/without-settings"}); err != nil {
		t.Fatal(err)
	}
	if calls := run.CallLog(); len(calls) != 1 {
		t.Fatalf("calls = %+v, want only the add", calls)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("settings.json was created: %v", err)
	}
}

func TestClaude_SetSource_FailedAddPutsTheEntryBack(t *testing.T) {
	a, home, run, _ := newSetSourceAdapter(t, cmdFailure("", "Failed to add marketplace: network down"))
	before := decodeJSON(t, readSettings(t, home))

	_, err := a.Marketplaces().SetSource(context.Background(), "m1", moved)
	if !errors.Is(err, domain.ErrCommandFailed) || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("err = %v, want the command's failure", err)
	}
	if len(run.CallLog()) != 1 {
		t.Fatalf("calls = %+v", run.CallLog())
	}
	if after := decodeJSON(t, readSettings(t, home)); !reflect.DeepEqual(before, after) {
		t.Errorf("settings = %v, want them as before: %v", after, before)
	}
}

func TestClaude_SetSource_RefusedBeforeAnythingChanges(t *testing.T) {
	tests := []struct {
		name    string
		mkt     string
		src     domain.MarketplaceSource
		wantErr error
		want    string
	}{
		{"another name at the new source", "m1", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/renamed"}, domain.ErrInvalidArgument, `owner/renamed holds the marketplace "renamed", not "m1"`},
		{"another name at the new branch", "m1", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/renamed", Ref: "beta"}, domain.ErrInvalidArgument, `owner/renamed at beta holds the marketplace "renamed", not "m1"`},
		{"no name at the new branch", "m1", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/nameless", Ref: "beta"}, domain.ErrInvalidArgument, "cannot read the marketplace from owner/nameless at beta: the catalog declares no name"},
		{"unreadable new source", "m1", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/missing"}, domain.ErrInvalidArgument, "cannot read the marketplace from owner/missing:"},
		{"a ref the new source lacks", "m1", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1-moved", Ref: "nope"}, domain.ErrInvalidArgument, "cannot read the marketplace from owner/m1-moved at nope:"},
		{"an invalid ref", "m1", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1-moved", Ref: "a..b"}, domain.ErrInvalidArgument, "a..b"},
		{"an invalid source", "m1", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "-owner/x"}, domain.ErrInvalidArgument, "-owner/x"},
		{"an unknown marketplace", "nope", moved, domain.ErrNotFound, "nope"},
		{"an option as the name", "--all", moved, domain.ErrInvalidArgument, "--all"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, home, run, _ := newSetSourceAdapter(t)
			before := readSettings(t, home)
			_, err := a.Marketplaces().SetSource(context.Background(), tc.mkt, tc.src)
			if !errors.Is(err, tc.wantErr) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %v mentioning %q", err, tc.wantErr, tc.want)
			}
			if calls := run.CallLog(); len(calls) != 0 {
				t.Errorf("calls = %+v, want none", calls)
			}
			if after := readSettings(t, home); after != before {
				t.Errorf("settings.json changed:\n%s", after)
			}
		})
	}
}

func TestClaude_SetSource_DeclaredOnlyMarketplace(t *testing.T) {
	a, home, run, _ := newSetSourceAdapter(t)
	src := domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/team/moved.git"}
	if _, err := a.Marketplaces().SetSource(context.Background(), "team", src); err != nil {
		t.Fatal(err)
	}
	if calls := run.CallLog(); len(calls) != 1 || calls[0].Args[len(calls[0].Args)-1] != src.Value {
		t.Fatalf("calls = %+v", calls)
	}
	if strings.Contains(readSettings(t, home), "team/plugins.git") {
		t.Error("the old entry for team is still in settings.json")
	}
}
