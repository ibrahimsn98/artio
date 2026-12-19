package claudecode

import (
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // G505: git object ids are SHA-1, not a security check
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

var errNoAnswer = errors.New("fake remote: no canned answer")

// fakeRemote is a concurrency-safe shared.Remote. Keys: LsRemote
// "url#ref", FetchFile "url#ref#path", HTTPGet the URL.
type fakeRemote struct {
	mu    sync.Mutex
	shas  map[string]string
	files map[string]string // content; the commit sha is shaB
	http  map[string]string
	calls []string
}

func (f *fakeRemote) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeRemote) LsRemote(_ context.Context, url, ref string) (string, error) {
	f.record("ls " + url + "#" + ref)
	if sha, ok := f.shas[url+"#"+ref]; ok {
		return sha, nil
	}
	return "", errNoAnswer
}

func (f *fakeRemote) FetchFile(_ context.Context, url, ref, _, path string) ([]byte, string, error) {
	key := url + "#" + ref + "#" + path
	f.record("fetch " + key)
	if s, ok := f.files[key]; ok {
		return []byte(s), shaB, nil
	}
	return nil, "", errNoAnswer
}

// FetchFiles answers from files like FetchFile, leaving out paths it has no
// answer for; the commit sha is ref, or shaB for HEAD.
func (f *fakeRemote) FetchFiles(_ context.Context, url, ref string, paths []string) (map[string][]byte, string, error) {
	f.record("fetchfiles " + url + "#" + ref + "#" + strings.Join(paths, ","))
	files := map[string][]byte{}
	for _, p := range paths {
		if s, ok := f.files[url+"#"+ref+"#"+p]; ok {
			files[p] = []byte(s)
		}
	}
	return files, cmp.Or(ref, shaB), nil
}

// ListTree lists the files it has at url#ref under dirs ("." for all), by
// the same keys as FetchFile, with their git object ids.
func (f *fakeRemote) ListTree(_ context.Context, url, ref string, dirs []string) (map[string]string, error) {
	f.record("listtree " + url + "#" + ref + "#" + strings.Join(dirs, ","))
	out := map[string]string{}
	for key, data := range f.files {
		p, ok := strings.CutPrefix(key, url+"#"+ref+"#")
		if ok && slices.ContainsFunc(dirs, func(d string) bool { return d == "." || strings.HasPrefix(p, d+"/") }) {
			out[p] = gitBlobID([]byte(data))
		}
	}
	return out, nil
}

// gitBlobID is the object id git gives a file holding data, computed here
// independently of the code under test.
func gitBlobID(data []byte) string {
	sum := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(data))), data...)) //nolint:gosec // G401: git object ids are SHA-1
	return hex.EncodeToString(sum[:])
}

func (f *fakeRemote) HTTPGet(_ context.Context, url string) ([]byte, error) {
	f.record("get " + url)
	if s, ok := f.http[url]; ok {
		return []byte(s), nil
	}
	return nil, errNoAnswer
}

func (f *fakeRemote) NPMLatest(_ context.Context, pkg string) (string, error) {
	f.record("npm " + pkg)
	return "", errNoAnswer
}

// gitRunner answers `git -C <dir> rev-parse HEAD` from heads (a missing dir
// fails) and records every command. It is safe for concurrent use.
type gitRunner struct {
	mu    sync.Mutex
	heads map[string]string
	cmds  []execx.Cmd
}

func (g *gitRunner) Run(_ context.Context, c execx.Cmd) (execx.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cmds = append(g.cmds, c)
	if c.Path == "git" && len(c.Args) == 4 && c.Args[0] == "-C" && c.Args[2] == "rev-parse" && c.Args[3] == "HEAD" {
		if sha, ok := g.heads[c.Args[1]]; ok {
			return execx.Result{Stdout: sha + "\n"}, nil
		}
	}
	return execx.Result{}, &execx.ExitError{Cmd: append([]string{c.Path}, c.Args...), ExitCode: 128, Stderr: "fatal: not a git repository"}
}

func (g *gitRunner) calls() []execx.Cmd {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.cmds)
}

const manifestRel = ".claude-plugin/marketplace.json"

// m1Upstream is marketplace m1's manifest on GitHub.
const m1Upstream = `{
  "name": "m1",
  "plugins": [
    {"name": "p1", "version": "1.2.0", "source": "./plugins/p1"},
    {"name": "p2", "version": "2.0.0", "source": "./plugins/p2"},
    {"name": "p3", "source": {"source": "github", "repo": "owner/p3"}}
  ]
}`

// checkFixture extends the fixture with a local-directory marketplace "lm"
// and a URL marketplace "um", and returns the adapter, the home and fakes.
func checkFixture(t *testing.T) (*Adapter, string, *fakeRemote, *gitRunner) {
	t.Helper()
	home := copyHome(t)
	lm := filepath.Join(home, "dev", "lm")
	um := filepath.Join(home, ".claude", "plugins", "marketplaces", "um")
	m1 := filepath.Join(home, ".claude", "plugins", "marketplaces", "m1")
	const umManifest = `{"name": "um", "plugins": []}`
	writeFile(t, filepath.Join(lm, manifestRel), `{"name": "lm", "plugins": [{"name": "lp", "source": "./lp"}]}`)
	writeFile(t, filepath.Join(um, manifestRel), umManifest)
	writeFile(t, filepath.Join(home, ".claude", "plugins", "known_marketplaces.json"), fmt.Sprintf(`{
  "m1": {"source": {"source": "github", "repo": "owner/m1"}, "installLocation": %q},
  "lm": {"source": {"source": "directory", "path": %q}, "installLocation": %q},
  "um": {"source": {"source": "url", "url": "https://example.com/um.json"}, "installLocation": %q}
}`, m1, lm, lm, um))

	rem := &fakeRemote{
		files: map[string]string{"https://github.com/owner/m1.git##" + manifestRel: m1Upstream},
		// Served with a final newline that Claude Code drops when it saves
		// the catalog.
		http: map[string]string{"https://example.com/um.json": umManifest + "\n"},
		shas: map[string]string{
			"https://github.com/owner/p3.git#":         "3333333333333333333333333333333333333333",
			"https://github.com/owner/skills.git#HEAD": shaB,
		},
	}
	run := &gitRunner{heads: map[string]string{m1: shaA}}
	o := testOptions(t, home, run)
	o.Remote = rem
	return New(o), home, rem, run
}

func TestClaude_UpdatesCheck(t *testing.T) {
	a, home, rem, run := checkFixture(t)
	got, err := a.Updates().Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	lmHash := shared.CatalogDigest([]byte(`{"name": "lm", "plugins": [{"name": "lp", "source": "./lp"}]}`))
	umHash := shared.CatalogDigest([]byte(`{"name": "um", "plugins": []}`))
	item := func(kind domain.ResourceKind, ref, cur, latest string, st domain.UpdateState) domain.UpdateStatus {
		return domain.UpdateStatus{Tool: domain.ClaudeCode, Kind: kind, Ref: ref, Current: cur, Latest: latest, State: st}
	}
	want := []domain.UpdateStatus{
		// A local directory is identified by its catalog's content hash.
		item(domain.KindMarketplace, "lm", lmHash, lmHash, domain.StateUpToDate),
		// A clone by its HEAD commit (git rev-parse), against upstream's.
		item(domain.KindMarketplace, "m1", shaA, shaB, domain.StateAvailable),
		// "team" is declared in settings only: no local copy, and here no
		// upstream answer either.
		{Tool: domain.ClaudeCode, Kind: domain.KindMarketplace, Ref: "team", State: domain.StateUnknown,
			Error: "fetch marketplace manifest: " + errNoAnswer.Error()},
		// A URL marketplace by its catalog's content hash too: its data, so
		// the newline the saved copy lacks does not count.
		item(domain.KindMarketplace, "um", umHash, umHash, domain.StateUpToDate),
		item(domain.KindPlugin, "p1@m1", "1.0.0", "1.2.0", domain.StateAvailable),
		item(domain.KindPlugin, "p2@m1", "2.0.0", "2.0.0", domain.StateUpToDate),
		// No version on either side: compared by commit.
		item(domain.KindPlugin, "p3@m1", "3333333333333333333333333333333333333333", "3333333333333333333333333333333333333333", domain.StateUpToDate),
		item(domain.KindSkill, "s2", shaA, shaB, domain.StateAvailable),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}

	m1 := filepath.Join(home, ".claude", "plugins", "marketplaces", "m1")
	calls := run.calls()
	if len(calls) != 1 || calls[0].Path != "git" || !slices.Equal(calls[0].Args, []string{"-C", m1, "rev-parse", "HEAD"}) {
		t.Fatalf("runner calls = %+v, want only git -C %s rev-parse HEAD (never git for local or url sources, never claude)", calls, m1)
	}
	if calls[0].Timeout <= 0 {
		t.Fatalf("git ran without a timeout")
	}
	remoteCalls := rem.calls
	slices.Sort(remoteCalls)
	wantRemote := []string{
		"fetch https://git.example.com/team/plugins.git##" + manifestRel,
		"fetch https://github.com/owner/m1.git##" + manifestRel,
		// p1 and p2 are kept in m1's repository: their plugin.json there,
		// in one read at the commit m1's manifest came from.
		"fetchfiles https://github.com/owner/m1.git#" + shaB + "#plugins/p1/.claude-plugin/plugin.json,plugins/p2/.claude-plugin/plugin.json",
		"get https://example.com/um.json",
		"ls https://github.com/owner/p3.git#",
		"ls https://github.com/owner/skills.git#HEAD",
	}
	if !slices.Equal(remoteCalls, wantRemote) {
		t.Fatalf("remote calls = %v, want %v", remoteCalls, wantRemote)
	}
}

func TestClaude_UpdatesCheck_LocalIdentityErrors(t *testing.T) {
	a, home, rem, run := checkFixture(t)
	run.heads = nil // m1's rev-parse fails
	rem.files["https://git.example.com/team/plugins.git##"+manifestRel] = `{"name": "team"}`
	got, err := a.Updates().Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byRef := map[string]domain.UpdateStatus{}
	for _, st := range got {
		byRef[string(st.Kind)+":"+st.Ref] = st
	}
	m1 := byRef["marketplace:m1"]
	if m1.State != domain.StateUnknown || m1.Latest != shaB || !strings.Contains(m1.Error, "rev-parse") ||
		!strings.Contains(m1.Error, filepath.Join(home, ".claude", "plugins", "marketplaces", "m1")) {
		t.Errorf("m1 = %+v, want unknown with the rev-parse error", m1)
	}
	team := byRef["marketplace:team"]
	if team.State != domain.StateUnknown || !strings.Contains(team.Error, "no local copy") {
		t.Errorf("team = %+v, want unknown: declared but not added", team)
	}
}

// gcsSHA is a .gcs-sha as Claude Code writes it for a marketplace it
// downloaded instead of cloning: the commit's first 12 digits, 8 zeros and
// 20 more digits.
func gcsSHA(commit string) string {
	return commit[:12] + "00000000" + "0123456789abcdef0123"
}

func TestClaude_UpdatesCheck_DownloadedMarketplace(t *testing.T) {
	cases := []struct {
		name     string
		gcs      string // .gcs-sha content; "" for none
		git      bool   // m1 is also a git checkout
		cur      string
		state    domain.UpdateState
		errPart  string
		gitCalls int
	}{
		{name: "current", gcs: gcsSHA(shaB), cur: shaB[:12], state: domain.StateUpToDate},
		{name: "behind", gcs: gcsSHA(shaA), cur: shaA[:12], state: domain.StateAvailable},
		{name: "final newline", gcs: gcsSHA(shaB) + "\n", cur: shaB[:12], state: domain.StateUpToDate},
		// A git checkout is read with git, whatever else is in it.
		{name: "git checkout", gcs: gcsSHA(shaB), git: true, cur: shaA, state: domain.StateAvailable, gitCalls: 1},
		// Anything but 40 lowercase hex digits is refused, not guessed at.
		{name: "short", gcs: shaB[:12], state: domain.StateUnknown, errPart: ".gcs-sha"},
		{name: "not hex", gcs: "z" + gcsSHA(shaB)[1:], state: domain.StateUnknown, errPart: ".gcs-sha"},
		{name: "upper case", gcs: strings.ToUpper(gcsSHA(shaB)), state: domain.StateUnknown, errPart: ".gcs-sha"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, home, _, run := checkFixture(t)
			m1 := filepath.Join(home, ".claude", "plugins", "marketplaces", "m1")
			writeFile(t, filepath.Join(m1, ".gcs-sha"), tc.gcs)
			if tc.git {
				if err := os.MkdirAll(filepath.Join(m1, ".git"), 0o750); err != nil {
					t.Fatal(err)
				}
			} else {
				run.heads = nil // git would fail: no checkout
			}
			got, err := a.Updates().Check(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var st domain.UpdateStatus
			for _, s := range got {
				if s.Kind == domain.KindMarketplace && s.Ref == "m1" {
					st = s
				}
			}
			if st.Current != tc.cur || st.Latest != shaB || st.State != tc.state ||
				(tc.errPart == "") != (st.Error == "") || !strings.Contains(st.Error, tc.errPart) {
				t.Errorf("m1 = %+v, want current %q latest %s state %s error ~%q", st, tc.cur, shaB, tc.state, tc.errPart)
			}
			if calls := run.calls(); len(calls) != tc.gitCalls {
				t.Errorf("runner calls = %+v, want %d", calls, tc.gitCalls)
			}
		})
	}
}

func TestClaude_UpdatesCheck_ReadErrorFails(t *testing.T) {
	a, home, _, _ := checkFixture(t)
	writeFile(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), `{"version": 1}`)
	if _, err := a.Updates().Check(context.Background()); err == nil || !strings.Contains(err.Error(), "installed_plugins.json") {
		t.Fatalf("err = %v, want an error naming installed_plugins.json", err)
	}
}

// A plugin kept in its marketplace's repository that declares no version is
// compared by its files: the installed copy at its installPath against its
// directory upstream, leaving out Claude Code's markers.
func TestClaude_UpdatesCheck_VersionlessPluginByFiles(t *testing.T) {
	a, home, rem, _ := checkFixture(t)
	const m1URL = "https://github.com/owner/m1.git"
	rem.files[m1URL+"##"+manifestRel] = `{"name": "m1", "plugins": [{"name": "p3", "source": "./plugins/p3"}]}`
	rem.files[m1URL+"#"+shaB+"#plugins/p3/.claude-plugin/plugin.json"] = `{"name": "p3"}`
	rem.files[m1URL+"#"+shaB+"#plugins/p3/README.md"] = "p3\n"
	install := filepath.Join(home, ".claude", "plugins", "cache", "m1", "p3", "unknown")
	writeFile(t, filepath.Join(install, ".claude-plugin", "plugin.json"), `{"name": "p3"}`)
	writeFile(t, filepath.Join(install, "README.md"), "p3\n")
	writeFile(t, filepath.Join(install, ".in_use", "4242"), "")

	p3 := func() domain.UpdateStatus {
		t.Helper()
		got, err := a.Updates().Check(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(got, func(s domain.UpdateStatus) bool { return s.Ref == "p3@m1" })
		if i < 0 {
			t.Fatalf("no status for p3@m1 in %+v", got)
		}
		return got[i]
	}
	want := domain.UpdateStatus{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "p3@m1", Current: "unknown", Latest: "unknown", State: domain.StateUpToDate}
	if got := p3(); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if !slices.Contains(rem.calls, "listtree "+m1URL+"#"+shaB+"#plugins/p3") {
		t.Fatalf("remote calls = %v, want p3's directory listed at %s", rem.calls, shaB)
	}

	writeFile(t, filepath.Join(install, "README.md"), "p3, edited\n")
	const reason = "installed copy differs from upstream: README.md; with no version to compare, an update does not replace it: reinstall the plugin"
	if got := p3(); got.State != domain.StateUnknown || got.Error != reason {
		t.Fatalf("got %+v, want unknown with %q", got, reason)
	}
}
