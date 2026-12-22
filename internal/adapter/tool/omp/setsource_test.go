package omp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

const catalogRel = ".claude-plugin/marketplace.json"

var movedOfficial = domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/official-moved"}

// newSetSourceAdapter is newTestAdapter with a remote whose catalogs at
// owner/official-moved and owner/renamed are named official and renamed.
func newSetSourceAdapter(t *testing.T, responses ...execxtest.FakeResponse) (*Adapter, string, *execxtest.Fake, *fakeRemote) {
	t.Helper()
	home := copyHome(t)
	run := &execxtest.Fake{Responses: responses}
	rem := &fakeRemote{files: map[string]string{
		"https://github.com/owner/official-moved.git##" + catalogRel: `{"name":"official","plugins":[]}`,
		"https://github.com/owner/renamed.git##" + catalogRel:        `{"name":"renamed","plugins":[]}`,
	}}
	o := testOptions(t, home, run)
	o.Remote = rem
	return New(o), home, run, rem
}

func ompFailure(stderr string) execxtest.FakeResponse {
	return execxtest.FakeResponse{
		Result: execx.Result{Stderr: stderr, ExitCode: 1},
		Err:    &execx.ExitError{Cmd: []string{"omp"}, ExitCode: 1, Stderr: stderr},
	}
}

func argvs(calls []execxtest.Call) [][]string {
	out := make([][]string, len(calls))
	for i, c := range calls {
		out[i] = c.Args
	}
	return out
}

var (
	removeOfficial = []string{"plugin", "marketplace", "remove", "official"}
	addMoved       = []string{"plugin", "marketplace", "add", "owner/official-moved"}
	addOld         = []string{"plugin", "marketplace", "add", "owner/official"}
)

func TestOMP_SetSource_RemovesThenAdds(t *testing.T) {
	a, _, run, _ := newSetSourceAdapter(t)
	res, err := a.Marketplaces().SetSource(context.Background(), "official", movedOfficial)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{removeOfficial, addMoved}
	if got := argvs(run.CallLog()); !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("argv = %q, want %q", got, want)
	}
	if len(res.Commands) != 2 || res.File != "" || len(res.Notes) != 0 {
		t.Fatalf("result = %+v, want two commands and nothing else", res)
	}
}

func TestOMP_SetSource_FailedAddPutsTheOldSourceBack(t *testing.T) {
	a, _, run, _ := newSetSourceAdapter(t, execxtest.FakeResponse{}, ompFailure("clone failed: network down\n"))
	res, err := a.Marketplaces().SetSource(context.Background(), "official", movedOfficial)
	var ce *domain.CommandError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("err = %v, want the add's failure", err)
	}
	if !strings.Contains(err.Error(), "added back") {
		t.Errorf("err = %v, want it to say the old source was added back", err)
	}
	want := [][]string{removeOfficial, addMoved, addOld}
	if got := argvs(run.CallLog()); !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("argv = %q, want %q", got, want)
	}
	if len(res.Commands) != 3 {
		t.Errorf("commands = %q, want all three", res.Commands)
	}
}

func TestOMP_SetSource_FailedUndoSaysWhatToRun(t *testing.T) {
	a, _, run, _ := newSetSourceAdapter(t, execxtest.FakeResponse{}, ompFailure("network down\n"), ompFailure("still down\n"))
	_, err := a.Marketplaces().SetSource(context.Background(), "official", movedOfficial)
	if !errors.Is(err, domain.ErrCommandFailed) {
		t.Fatalf("err = %v, want a command failure", err)
	}
	for _, want := range []string{"network down", "still down", "omp plugin marketplace add owner/official"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
	if n := len(run.CallLog()); n != 3 {
		t.Errorf("%d calls, want 3", n)
	}
}

func TestOMP_SetSource_FailedRemoveStops(t *testing.T) {
	a, _, run, _ := newSetSourceAdapter(t, ompFailure("locked\n"))
	if _, err := a.Marketplaces().SetSource(context.Background(), "official", movedOfficial); !errors.Is(err, domain.ErrCommandFailed) {
		t.Fatalf("err = %v, want the remove's failure", err)
	}
	if got := argvs(run.CallLog()); len(got) != 1 {
		t.Fatalf("argv = %q, want only the remove", got)
	}
}

func TestOMP_SetSource_RefusedBeforeAnythingChanges(t *testing.T) {
	entry := func(source string) string {
		return `{"version": 1, "marketplaces": [{"name": "official", "source": ` + source + `}]}`
	}
	tests := []struct {
		name    string
		file    string // marketplaces.json; "" keeps the fixture
		mkt     string
		src     domain.MarketplaceSource
		wantErr error
		want    string
	}{
		{"another name at the new source", "", "official", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/renamed"}, domain.ErrInvalidArgument, `owner/renamed holds the marketplace "renamed", not "official"`},
		{"unreadable new source", "", "official", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/missing"}, domain.ErrInvalidArgument, "owner/missing"},
		{"a ref", "", "official", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/official-moved", Ref: "v2"}, domain.ErrNotSupported, "ref"},
		{"an unknown marketplace", "", "nope", movedOfficial, domain.ErrNotFound, "nope"},
		{"a current source with a ref", entry(`{"source": "github", "repo": "owner/official", "ref": "v1"}`), "official", movedOfficial, domain.ErrNotSupported, "v1"},
		{"a current source artio cannot read", entry(`42`), "official", movedOfficial, domain.ErrNotSupported, "official"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, home, run, _ := newSetSourceAdapter(t)
			if tc.file != "" {
				writeFile(t, filepath.Join(home, ".omp", "marketplaces.json"), tc.file)
			}
			_, err := a.Marketplaces().SetSource(context.Background(), tc.mkt, tc.src)
			if !errors.Is(err, tc.wantErr) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %v mentioning %q", err, tc.wantErr, tc.want)
			}
			if calls := run.CallLog(); len(calls) != 0 {
				t.Errorf("calls = %+v, want none", calls)
			}
		})
	}
}

func TestOMP_SetSource_ConfigDirOverrideRefuses(t *testing.T) {
	home := copyHome(t)
	other := filepath.Join(t.TempDir(), "omp")
	if err := os.CopyFS(other, os.DirFS(filepath.Join(home, ".omp"))); err != nil {
		t.Fatal(err)
	}
	run := &execxtest.Fake{}
	rem := &fakeRemote{}
	o := testOptions(t, home, run)
	o.ConfigDir, o.Remote = other, rem
	_, err := New(o).Marketplaces().SetSource(context.Background(), "official", movedOfficial)
	if !errors.Is(err, domain.ErrNotSupported) || len(run.CallLog()) != 0 || len(rem.calls) != 0 {
		t.Fatalf("err = %v, calls = %+v, remote calls = %q; want ErrNotSupported before anything", err, run.CallLog(), rem.calls)
	}
}
