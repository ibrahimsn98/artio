package omp

import (
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // G505: git object ids are SHA-1, not a security check
	"encoding/hex"
	"errors"
	"fmt"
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

const manifestRel = ".claude-plugin/marketplace.json"

// fakeRemote is a concurrency-safe shared.Remote. Keys: FetchFile
// "url#ref#path" (the commit sha is shaB), HTTPGet the URL.
type fakeRemote struct {
	mu    sync.Mutex
	files map[string]string
	calls []string
}

func (f *fakeRemote) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeRemote) LsRemote(_ context.Context, url, ref string) (string, error) {
	f.record("ls " + url + "#" + ref)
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

// upstream is marketplace "official" on GitHub: gopls-lsp has a newer
// version than the installed 1.0.0.
const upstream = `{
  "name": "official",
  "plugins": [
    {"name": "gopls-lsp", "version": "1.1.0", "source": "./plugins/gopls-lsp"},
    {"name": "other", "version": "0.1.0", "source": "./plugins/other"}
  ]
}`

const officialURL = "https://github.com/owner/official.git"

func updateFixture(t *testing.T, upstreamManifest string) (*Adapter, string, *fakeRemote, *gitRunner) {
	t.Helper()
	home := copyHome(t)
	rem := &fakeRemote{files: map[string]string{officialURL + "##" + manifestRel: upstreamManifest}}
	run := &gitRunner{heads: map[string]string{}}
	o := testOptions(t, home, run)
	o.Remote = rem
	return New(o), home, rem, run
}

// officialDir is OMP's clone of marketplace "official"; its catalogPath is
// the marketplace.json at the clone root.
func officialDir(home string) string {
	return filepath.Join(home, ".omp", "plugins", "cache", "marketplaces", "official")
}

func makeClone(t *testing.T, home string) string {
	t.Helper()
	dir := officialDir(home)
	writeFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	return dir
}

func statuses(t *testing.T, a *Adapter) []domain.UpdateStatus {
	t.Helper()
	got, err := a.Updates().Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func item(kind domain.ResourceKind, ref, cur, latest string, st domain.UpdateState) domain.UpdateStatus {
	return domain.UpdateStatus{Tool: domain.OMP, Kind: kind, Ref: ref, Current: cur, Latest: latest, State: st}
}

// A github marketplace without a .git directory has no identity to compare:
// the root marketplace.json is re-serialized by OMP, so it is never hashed.
func TestOMP_UpdatesCheck(t *testing.T) {
	a, _, rem, run := updateFixture(t, upstream)
	got := statuses(t, a)
	want := []domain.UpdateStatus{
		{
			Tool: domain.OMP, Kind: domain.KindMarketplace, Ref: "official", Latest: shaB, State: domain.StateUnknown,
			Error: `marketplace "official": no git checkout to compare`,
		},
		item(domain.KindPlugin, "gopls-lsp@official", "1.0.0", "1.1.0", domain.StateAvailable),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	// npm plugins (superpowers, @scope/pkg) have no marketplace and are not checked.
	if calls := run.calls(); len(calls) != 0 {
		t.Fatalf("runner calls = %+v, want none: no git without a .git directory, and never omp", calls)
	}
	if want := []string{
		"fetch " + officialURL + "##" + manifestRel,
		"fetchfiles " + officialURL + "#" + shaB + "#plugins/gopls-lsp/.claude-plugin/plugin.json",
	}; !slices.Equal(rem.calls, want) {
		t.Fatalf("remote calls = %v, want %v", rem.calls, want)
	}
}

// A github marketplace that is a git clone is identified by its HEAD commit.
func TestOMP_UpdatesCheck_GitClone(t *testing.T) {
	a, home, _, run := updateFixture(t, upstream)
	dir := makeClone(t, home)
	run.heads[dir] = shaA
	got := statuses(t, a)
	if want := item(domain.KindMarketplace, "official", shaA, shaB, domain.StateAvailable); got[0] != want {
		t.Fatalf("got %+v, want %+v", got[0], want)
	}
	calls := run.calls()
	if len(calls) != 1 || calls[0].Path != "git" || !slices.Equal(calls[0].Args, []string{"-C", dir, "rev-parse", "HEAD"}) || calls[0].Timeout <= 0 {
		t.Fatalf("runner calls = %+v, want only git -C %s rev-parse HEAD, with a timeout", calls, dir)
	}

	run.heads[dir] = shaB
	if got := statuses(t, a)[0]; got.State != domain.StateUpToDate || got.Current != shaB {
		t.Fatalf("got %+v, want up to date at %s", got, shaB)
	}
}

// A local-directory marketplace is compared by catalog hash, even when it
// is itself a git checkout: its upstream identity is the file, not a commit.
// The hash is of the catalog's data: OMP re-serializes its copy.
func TestOMP_UpdatesCheck_LocalSourceUsesHash(t *testing.T) {
	a, home, _, run := updateFixture(t, upstream)
	src := filepath.Join(home, "dev", "lm")
	const lm = `{"name": "lm", "plugins": []}`
	writeFile(t, filepath.Join(src, manifestRel), lm)
	writeFile(t, filepath.Join(src, ".git", "HEAD"), "ref: refs/heads/main\n")
	catalog := filepath.Join(home, ".omp", "plugins", "cache", "marketplaces", "lm", "marketplace.json")
	writeFile(t, catalog, "{\n  \"name\": \"lm\",\n  \"plugins\": []\n}")
	writeFile(t, filepath.Join(home, ".omp", "marketplaces.json"), `{"version": 1, "marketplaces": [
  {"name": "lm", "sourceType": "local", "sourceUri": "`+src+`", "catalogPath": "`+catalog+`"}
]}`)
	got := statuses(t, a)
	if want := item(domain.KindMarketplace, "lm", shared.CatalogDigest([]byte(lm)), shared.CatalogDigest([]byte(lm)), domain.StateUpToDate); got[0] != want {
		t.Fatalf("got %+v, want %+v", got[0], want)
	}
	if calls := run.calls(); len(calls) != 0 {
		t.Fatalf("runner calls = %+v, want none", calls)
	}
}

func TestOMP_UpdatesCheck_LocalIdentityErrors(t *testing.T) {
	a, home, _, run := updateFixture(t, upstream)
	dir := makeClone(t, home) // rev-parse fails: no head known
	got := statuses(t, a)[0]
	if got.State != domain.StateUnknown || got.Latest != shaB || !strings.Contains(got.Error, "rev-parse") || !strings.Contains(got.Error, dir) {
		t.Fatalf("got %+v, want unknown with the rev-parse error", got)
	}
	if len(run.calls()) != 1 {
		t.Fatalf("calls = %+v", run.calls())
	}

	// A marketplace entry without a catalogPath has no local copy.
	b, bhome, _, _ := updateFixture(t, upstream)
	writeFile(t, filepath.Join(bhome, ".omp", "marketplaces.json"),
		`{"version": 1, "marketplaces": [{"name": "official", "sourceType": "github", "sourceUri": "owner/official"}]}`)
	got = statuses(t, b)[0]
	if got.State != domain.StateUnknown || !strings.Contains(got.Error, "no local copy") {
		t.Fatalf("got %+v, want unknown with no local copy", got)
	}
}

func TestOMP_UpdatesCheck_ReadErrorFails(t *testing.T) {
	a, home, _, _ := updateFixture(t, upstream)
	writeFile(t, filepath.Join(home, ".omp", "plugins", "installed_plugins.json"), `{"version": 1}`)
	if _, err := a.Updates().Check(context.Background()); err == nil || !strings.Contains(err.Error(), "installed_plugins.json") {
		t.Fatalf("err = %v, want an error naming installed_plugins.json", err)
	}
}

// A plugin kept in the marketplace's repository that declares no version is
// compared by its files: the installed copy at its installPath against its
// directory upstream.
func TestOMP_UpdatesCheck_VersionlessPluginByFiles(t *testing.T) {
	a, home, rem, _ := updateFixture(t, `{"name": "official", "plugins": [{"name": "gopls-lsp", "source": "./plugins/gopls-lsp"}]}`)
	skill := filepath.Join(home, ".omp", "plugins", "cache", "official", "gopls-lsp", "1.0.0", "skills", "lsp", "SKILL.md")
	rem.files[officialURL+"#"+shaB+"#plugins/gopls-lsp/skills/lsp/SKILL.md"] = readFile(t, skill)

	if got, want := statuses(t, a)[1], item(domain.KindPlugin, "gopls-lsp@official", "1.0.0", "1.0.0", domain.StateUpToDate); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if !slices.Contains(rem.calls, "listtree "+officialURL+"#"+shaB+"#plugins/gopls-lsp") {
		t.Fatalf("remote calls = %v, want gopls-lsp's directory listed at %s", rem.calls, shaB)
	}

	writeFile(t, skill, "edited")
	// A version is recorded, so OMP can tell an update apart: no advice to reinstall.
	const reason = "installed copy differs from upstream: skills/lsp/SKILL.md"
	if got := statuses(t, a)[1]; got.State != domain.StateUnknown || got.Error != reason {
		t.Fatalf("got %+v, want unknown with %q", got, reason)
	}
}
