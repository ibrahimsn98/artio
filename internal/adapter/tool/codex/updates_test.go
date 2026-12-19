package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// Codex records no installed revision for a git marketplace: it gets its
// upstream head but stays unknown. A plugin from a local marketplace is
// compared with the version it declares there; one whose marketplace is not
// configured is unknown. Shared skills are compared by commit. Local
// marketplaces cannot be upgraded and are not listed.
func TestCodex_UpdatesCheck(t *testing.T) {
	if noRevisionReason != "Codex records no installed revision for marketplaces" ||
		noUpstreamReason != "Codex records no upstream version for plugins from a Git marketplace" {
		t.Fatalf("reasons = %q, %q", noRevisionReason, noUpstreamReason)
	}
	a, _, rem, run := updateFixture(t, map[string]string{teamURL + "#main": shaB, skillsURL + "#HEAD": shaB})
	got := statuses(t, a)
	want := []domain.UpdateStatus{
		{Tool: domain.Codex, Kind: domain.KindMarketplace, Ref: "team", Latest: shaB, State: domain.StateUnknown, Error: noRevisionReason},
		{Tool: domain.Codex, Kind: domain.KindPlugin, Ref: "browser@openai-bundled", Current: "26.1212.41730", State: domain.StateUnknown,
			Error: `marketplace "openai-bundled" is not configured`},
		// Neither lint's catalog entry nor a .codex-plugin/plugin.json declares a version.
		{Tool: domain.Codex, Kind: domain.KindPlugin, Ref: "lint@local-mkt", State: domain.StateUnknown,
			Error: "neither .codex-plugin/plugin.json nor the marketplace entry declares a version"},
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

// A plugin from the user's ChatGPT account cannot be updated with artio,
// so the check leaves it out, as it does local marketplaces.
func TestCodex_UpdatesCheck_SkipsRemotePlugins(t *testing.T) {
	a, home, _, run := updateFixture(t, map[string]string{teamURL + "#main": shaB, skillsURL + "#HEAD": shaB})
	addRemotePlugin(t, home, "openai-curated-remote", "gmail", "0.1.10")
	for _, st := range statuses(t, a) {
		if st.Ref == "gmail@openai-curated-remote" {
			t.Fatalf("check lists %+v", st)
		}
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v", calls)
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

// A plugin from a local marketplace is compared with the version its
// .codex-plugin/plugin.json declares there; its installed version is the
// folder Codex caches it in. A plugin from a git marketplace stays unknown.
func TestCodex_UpdatesCheck_LocalMarketplacePlugins(t *testing.T) {
	a, home, _, _ := updateFixture(t, nil)
	mkt := filepath.Join(home, "code", "local-mkt")
	writeFile(t, filepath.Join(mkt, "plugins", "lint", ".codex-plugin", "plugin.json"), `{"name": "lint", "version": "1.2.0"}`)
	cache := filepath.Join(home, ".codex", "plugins", "cache")
	if err := os.MkdirAll(filepath.Join(cache, "local-mkt", "lint", "1.2.0"), 0o750); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(home, "code", "broken")
	writeFile(t, filepath.Join(broken, ".agents", "plugins", "marketplace.json"), "{")
	writeFile(t, configFile(home), readFile(t, configFile(home))+fmt.Sprintf(`
[marketplaces.broken]
source_type = "local"
source = %q

[marketplaces.empty]
source_type = "local"
source = %q

[marketplaces.odd]
source_type = "archive"
source = "not a source"

[plugins."deploy@team"]
[plugins."o@odd"]
[plugins."x@broken"]
[plugins."y@broken"]
[plugins."z@empty"]
`, broken, filepath.Join(home, "code", "empty")))

	byRef := func() map[string]domain.UpdateStatus {
		out := map[string]domain.UpdateStatus{}
		for _, st := range statuses(t, a) {
			out[st.Ref] = st
		}
		return out
	}
	plugin := func(ref, cur, latest string, state domain.UpdateState, reason string) domain.UpdateStatus {
		return domain.UpdateStatus{Tool: domain.Codex, Kind: domain.KindPlugin, Ref: ref, Current: cur, Latest: latest, State: state, Error: reason}
	}
	const brokenReason = "read .agents/plugins/marketplace.json in the marketplace: parse marketplace manifest: unexpected end of JSON input"
	got := byRef()
	for _, want := range []domain.UpdateStatus{
		plugin("lint@local-mkt", "1.2.0", "1.2.0", domain.StateUpToDate, ""),
		plugin("deploy@team", "", "", domain.StateUnknown, noUpstreamReason),
		plugin("o@odd", "", "", domain.StateUnknown, `marketplace "odd" has a source artio cannot read`),
		plugin("x@broken", "", "", domain.StateUnknown, brokenReason),
		plugin("y@broken", "", "", domain.StateUnknown, brokenReason),
		plugin("z@empty", "", "", domain.StateUnknown,
			"read .agents/plugins/marketplace.json in the marketplace: no such file or directory"),
	} {
		if got[want.Ref] != want {
			t.Errorf("got  %+v\nwant %+v", got[want.Ref], want)
		}
	}

	writeFile(t, filepath.Join(mkt, "plugins", "lint", ".codex-plugin", "plugin.json"), `{"name": "lint", "version": "1.3.0"}`)
	if got, want := byRef()["lint@local-mkt"], plugin("lint@local-mkt", "1.2.0", "1.3.0", domain.StateAvailable, ""); got != want {
		t.Errorf("after a newer plugin.json: got %+v, want %+v", got, want)
	}
}
