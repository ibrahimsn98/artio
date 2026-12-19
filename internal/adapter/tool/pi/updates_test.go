package pi

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

const (
	shaA      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	skillsURL = "https://github.com/owner/skills.git"
)

var errUnreachable = errors.New("fake remote: host unreachable")

// fakeRemote is a concurrency-safe shared.Remote: NPMLatest answers from npm
// (package name to version) and LsRemote from heads ("url#ref"); anything
// else fails.
type fakeRemote struct {
	mu    sync.Mutex
	npm   map[string]string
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

func (f *fakeRemote) FetchFile(_ context.Context, url, ref, _, path string) ([]byte, string, error) {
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
	if v, ok := f.npm[pkg]; ok {
		return v, nil
	}
	return "", errUnreachable
}

// callLog returns the calls so far, sorted.
func (f *fakeRemote) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.calls)
	slices.Sort(out)
	return out
}

func remoteAdapter(t *testing.T, npm, heads map[string]string) (*Adapter, string, *fakeRemote, *execxtest.Fake) {
	t.Helper()
	home := copyHome(t)
	rem := &fakeRemote{npm: npm, heads: heads}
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

func pluginStatuses(t *testing.T, a *Adapter) []domain.UpdateStatus {
	t.Helper()
	var out []domain.UpdateStatus
	for _, s := range statuses(t, a) {
		if s.Kind == domain.KindPlugin {
			out = append(out, s)
		}
	}
	return out
}

// An exact npm pin is compared with npm's latest; an unpinned npm package
// and a git source are unknown and not looked up; shared skills are
// compared by commit.
func TestPi_UpdatesCheck(t *testing.T) {
	a, _, rem, run := remoteAdapter(t,
		map[string]string{"@foo/pi-tools": "1.1.0", "baz": "2.0.0"},
		map[string]string{skillsURL + "#HEAD": shaB})
	want := []domain.UpdateStatus{
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:@foo/pi-tools@1.0.0", Current: "1.0.0", Latest: "1.1.0", State: domain.StateAvailable},
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "git:github.com/u/r", State: domain.StateUnknown, Error: "not an npm package; no version to compare"},
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:bar", State: domain.StateUnknown, Error: "not pinned to a version; nothing to compare"},
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:baz@2.0.0", Current: "2.0.0", Latest: "2.0.0", State: domain.StateUpToDate},
		{Tool: domain.Pi, Kind: domain.KindSkill, Ref: "shared1", Current: shaA, Latest: shaB, State: domain.StateAvailable},
	}
	if got := statuses(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	if want := []string{"ls " + skillsURL + "#HEAD", "npm @foo/pi-tools", "npm baz"}; !slices.Equal(rem.callLog(), want) {
		t.Fatalf("remote calls = %q, want %q", rem.callLog(), want)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v; an update check never runs pi", calls)
	}
}

// An unreachable registry makes the package unknown, with the error.
func TestPi_UpdatesCheck_RemoteError(t *testing.T) {
	a, _, _, _ := remoteAdapter(t, map[string]string{"baz": "2.1.0"}, nil)
	got := pluginStatuses(t, a)
	if len(got) != 4 {
		t.Fatalf("got %+v", got)
	}
	if s := got[0]; s.Ref != "npm:@foo/pi-tools@1.0.0" || s.State != domain.StateUnknown || s.Error != errUnreachable.Error() || s.Current != "1.0.0" {
		t.Fatalf("status = %+v", s)
	}
	if s := got[3]; s.State != domain.StateAvailable || s.Latest != "2.1.0" || s.Error != "" {
		t.Fatalf("status = %+v", s)
	}
}

// Ranges and tags are unknown and not looked up; pre-releases are opt-in by
// the pin; a source listed twice is checked once; local paths are skipped;
// object entries count like strings.
func TestPi_UpdatesCheck_Pins(t *testing.T) {
	a, home, rem, _ := remoteAdapter(t, map[string]string{"c": "1.3.0-rc.1", "d": "2.0.0", "e": "0.9.0"}, nil)
	writeFile(t, agentDir(home)+"/settings.json", `{"packages": [
		"npm:a@^1.2.0", "npm:b@latest", "npm:c@1.2.0", {"source": "npm:d@2.0.0-beta.1"},
		"npm:c@1.2.0", "npm:e@1.0.0", "./local", "/abs/path", "https://github.com/u/r@v1"]}`)
	want := []domain.UpdateStatus{
		{
			Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:a@^1.2.0", Current: "^1.2.0", State: domain.StateUnknown,
			Error: `pinned to "^1.2.0", not an exact version; nothing to compare`,
		},
		{
			Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:b@latest", Current: "latest", State: domain.StateUnknown,
			Error: `pinned to "latest", not an exact version; nothing to compare`,
		},
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:c@1.2.0", Current: "1.2.0", Latest: "1.3.0-rc.1", State: domain.StateUpToDate},
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:d@2.0.0-beta.1", Current: "2.0.0-beta.1", Latest: "2.0.0", State: domain.StateAvailable},
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "npm:e@1.0.0", Current: "1.0.0", Latest: "0.9.0", State: domain.StateUpToDate},
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "https://github.com/u/r@v1", State: domain.StateUnknown, Error: "not an npm package; no version to compare"},
	}
	if got := pluginStatuses(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	var npm []string
	for _, c := range rem.callLog() {
		if strings.HasPrefix(c, "npm ") {
			npm = append(npm, c)
		}
	}
	if want := []string{"npm c", "npm d", "npm e"}; !slices.Equal(npm, want) {
		t.Fatalf("npm calls = %q, want %q", npm, want)
	}
}

func TestPi_UpdatesCheck_NoRemote(t *testing.T) {
	a := New(testOptions(t, copyHome(t), &execxtest.Fake{}))
	got := statuses(t, a)
	if len(got) != 5 {
		t.Fatalf("got %+v", got)
	}
	if s := got[0]; s.State != domain.StateUnknown || !strings.Contains(s.Error, "no remote client") {
		t.Fatalf("pinned package = %+v", s)
	}
	if s := got[2]; s.Error != "not pinned to a version; nothing to compare" {
		t.Fatalf("unpinned package = %+v, want why it is unknown", s)
	}
	if s := got[4]; s.Ref != "shared1" || s.State != domain.StateUnknown || !strings.Contains(s.Error, "no remote client") {
		t.Fatalf("skill = %+v", s)
	}
}

func TestPi_UpdatesCheck_Files(t *testing.T) {
	a, home, _, _ := remoteAdapter(t, nil, nil)
	writeFile(t, agentDir(home)+"/settings.json", `{ broken`)
	var pe *fsx.ParseError
	if _, err := a.Updates().Check(context.Background()); !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a ParseError", err)
	}
	// No config at all: nothing to check.
	b := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if got := statuses(t, b); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestVersionState(t *testing.T) {
	for _, tt := range []struct {
		current, latest string
		want            domain.UpdateState
	}{
		{"1.2.0", "1.3.0", domain.StateAvailable},
		{"1.2.0", "1.2.0", domain.StateUpToDate},
		{"1.2.0", "1.1.9", domain.StateUpToDate},
		{"v1.2.0", "1.10.0", domain.StateAvailable},
		{"1.2.0", "1.3.0-rc.1", domain.StateUpToDate},
		{"1.3.0-rc.1", "1.3.0-rc.2", domain.StateAvailable},
		{"1.3.0-rc.1", "1.3.0", domain.StateAvailable},
		{"1.2.0", "", domain.StateUnknown},
		{"1.2.0", "0.0.0", domain.StateUnknown},
		{"1.2.0", "unknown", domain.StateUnknown},
		{"1.2.0", "a1b2c3d", domain.StateUnknown},
		{"^1.2.0", "1.3.0", domain.StateUnknown},
		{"0.0.0", "1.3.0", domain.StateUnknown},
	} {
		if got := shared.SemverState(tt.current, tt.latest); got != tt.want {
			t.Errorf("versionState(%q, %q) = %s, want %s", tt.current, tt.latest, got, tt.want)
		}
	}
}

func TestExactPin(t *testing.T) {
	for pin, want := range map[string]bool{
		"1.2.0": true, "v1.2.0": true, "1.2.0-beta.1": true, "1.2.0+build.5": true,
		"": false, "1.2": false, "^1.2.0": false, "~1.2.0": false, "latest": false, "1.x": false, ">=1.0.0": false,
	} {
		if got := shared.ExactPin(pin); got != want {
			t.Errorf("exactPin(%q) = %t, want %t", pin, got, want)
		}
	}
}

// A latest version npm reports that cannot be ordered with the pin leaves
// the package unknown, saying so.
func TestPi_UpdatesCheck_LatestNotSemver(t *testing.T) {
	a, home, _, _ := remoteAdapter(t, map[string]string{"c": "nightly"}, nil)
	writeFile(t, agentDir(home)+"/settings.json", `{"packages": ["npm:c@1.2.0"]}`)
	got := pluginStatuses(t, a)
	want := `npm's latest version "nightly" cannot be compared with "1.2.0"`
	if len(got) != 1 || got[0].State != domain.StateUnknown || got[0].Error != want {
		t.Fatalf("got %+v, want unknown with %q", got, want)
	}
}
