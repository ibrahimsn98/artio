package codex

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	teamURL   = "https://git.example.com/team/plugins.git"
	skillsURL = "https://github.com/owner/skills.git"
)

var errUnreachable = errors.New("fake remote: host unreachable")

// fakeRemote is a concurrency-safe shared.Remote whose LsRemote answers
// from heads ("url#ref"); anything else fails.
type fakeRemote struct {
	mu    sync.Mutex
	heads map[string]string
	calls []string
}

func (f *fakeRemote) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeRemote) LsRemote(_ context.Context, url, ref string) (string, error) {
	f.record("ls " + url + "#" + ref)
	if sha, ok := f.heads[url+"#"+ref]; ok {
		return sha, nil
	}
	return "", errUnreachable
}

func (f *fakeRemote) FetchFile(_ context.Context, url, ref, path string) ([]byte, string, error) {
	f.record("fetch " + url + "#" + ref + "#" + path)
	return nil, "", errUnreachable
}

func (f *fakeRemote) FetchFiles(_ context.Context, url, ref string, paths []string) (map[string][]byte, string, error) {
	f.record("fetchfiles " + url + "#" + ref + "#" + strings.Join(paths, ","))
	return nil, "", errUnreachable
}

func (f *fakeRemote) ListTree(_ context.Context, url, ref string, dirs []string) (map[string]string, error) {
	f.record("listtree " + url + "#" + ref + "#" + strings.Join(dirs, ","))
	return nil, errUnreachable
}

func (f *fakeRemote) HTTPGet(_ context.Context, url string) ([]byte, error) {
	f.record("get " + url)
	return nil, errUnreachable
}

func (f *fakeRemote) NPMLatest(_ context.Context, pkg string) (string, error) {
	f.record("npm " + pkg)
	return "", errUnreachable
}

func (f *fakeRemote) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.calls)
	slices.Sort(out)
	return out
}

func updateFixture(t *testing.T, heads map[string]string) (*Adapter, string, *fakeRemote, *execxtest.Fake) {
	t.Helper()
	home := copyHome(t)
	rem := &fakeRemote{heads: heads}
	run := &execxtest.Fake{}
	o := testOptions(t, home, run)
	o.Remote = rem
	return New(o), home, rem, run
}

func statuses(t *testing.T, a *Adapter) []domain.UpdateStatus {
	t.Helper()
	got, err := a.Updates().Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Codex records no installed revision for a git marketplace and no upstream
// version for a plugin: the marketplace gets its upstream head but stays
// unknown, plugins are unknown, and shared skills are compared by commit.
// Local marketplaces cannot be upgraded and are not listed.
func TestCodex_UpdatesCheck(t *testing.T) {
	if noRevisionReason != "Codex records no installed revision for marketplaces" ||
		noUpstreamReason != "Codex records no upstream version for plugins" {
		t.Fatalf("reasons = %q, %q", noRevisionReason, noUpstreamReason)
	}
	a, _, rem, run := updateFixture(t, map[string]string{teamURL + "#main": shaB, skillsURL + "#HEAD": shaB})
	got := statuses(t, a)
	want := []domain.UpdateStatus{
		{Tool: domain.Codex, Kind: domain.KindMarketplace, Ref: "team", Latest: shaB, State: domain.StateUnknown, Error: noRevisionReason},
		{Tool: domain.Codex, Kind: domain.KindPlugin, Ref: "browser@openai-bundled", Current: "26.1212.41730", State: domain.StateUnknown, Error: noUpstreamReason},
		{Tool: domain.Codex, Kind: domain.KindPlugin, Ref: "lint@local-mkt", State: domain.StateUnknown, Error: noUpstreamReason},
		{Tool: domain.Codex, Kind: domain.KindSkill, Ref: "s2", Current: shaA, Latest: shaB, State: domain.StateAvailable},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	if want := []string{"ls " + teamURL + "#main", "ls " + skillsURL + "#HEAD"}; !slices.Equal(rem.callLog(), want) {
		t.Fatalf("remote calls = %q, want %q", rem.callLog(), want)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v; an update check never runs codex", calls)
	}
}

// An unreachable upstream, or no remote client at all, makes its item
// unknown with the error; the check itself still succeeds.
func TestCodex_UpdatesCheck_RemoteErrors(t *testing.T) {
	a, _, _, _ := updateFixture(t, nil)
	got := statuses(t, a)
	if len(got) != 4 {
		t.Fatalf("got %+v, want four items", got)
	}
	if m := got[0]; m.Ref != "team" || m.State != domain.StateUnknown || m.Latest != "" || !strings.Contains(m.Error, errUnreachable.Error()) {
		t.Fatalf("marketplace = %+v, want unknown with the remote error", m)
	}
	if s := got[3]; s.Ref != "s2" || s.State != domain.StateUnknown || !strings.Contains(s.Error, errUnreachable.Error()) {
		t.Fatalf("skill = %+v, want unknown with the remote error", s)
	}

	o := testOptions(t, copyHome(t), &execxtest.Fake{})
	got = statuses(t, New(o))
	if m := got[0]; m.Ref != "team" || m.State != domain.StateUnknown || !strings.Contains(m.Error, "no remote client") {
		t.Fatalf("marketplace = %+v, want unknown naming the missing remote client", m)
	}
}

// A GitHub source is resolved at its clone URL; with no ref, at HEAD.
func TestCodex_UpdatesCheck_GitHubSource(t *testing.T) {
	a, home, rem, _ := updateFixture(t, map[string]string{"https://github.com/owner/repo.git#": shaA})
	writeFile(t, configFile(home), `[marketplaces.gh]
source_type = "git"
source = "owner/repo"
`)
	got := statuses(t, a)
	want := domain.UpdateStatus{Tool: domain.Codex, Kind: domain.KindMarketplace, Ref: "gh", Latest: shaA, State: domain.StateUnknown, Error: noRevisionReason}
	if len(got) == 0 || got[0] != want {
		t.Fatalf("got %+v, want first %+v", got, want)
	}
	if !slices.Contains(rem.callLog(), "ls https://github.com/owner/repo.git#") {
		t.Fatalf("remote calls = %q", rem.callLog())
	}
}

func TestCodex_UpdatesCheck_ReadErrorFails(t *testing.T) {
	a, home, _, _ := updateFixture(t, nil)
	writeFile(t, configFile(home), "[broken\n")
	_, err := a.Updates().Check(context.Background())
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || pe.Path != configFile(home) {
		t.Fatalf("err = %v, want a ParseError naming config.toml", err)
	}
}
