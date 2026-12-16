package omp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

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

func (f *fakeRemote) FetchFile(_ context.Context, url, ref, path string) ([]byte, string, error) {
	key := url + "#" + ref + "#" + path
	f.record("fetch " + key)
	if s, ok := f.files[key]; ok {
		return []byte(s), shaB, nil
	}
	return nil, "", errNoAnswer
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

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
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

func officialDir(home string) string {
	return filepath.Join(home, ".omp", "plugins", "marketplaces", "official")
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

// A marketplace without a .git directory is identified by the sha256 of its
// catalog file, and compared with the hash of the upstream manifest.
func TestOMP_UpdatesCheck(t *testing.T) {
	a, home, rem, run := updateFixture(t, upstream)
	local, err := os.ReadFile(filepath.Join(officialDir(home), manifestRel)) //nolint:gosec // G304: a test file under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	got := statuses(t, a)
	want := []domain.UpdateStatus{
		item(domain.KindMarketplace, "official", sha256Hex(local), sha256Hex([]byte(upstream)), domain.StateAvailable),
		item(domain.KindPlugin, "gopls-lsp@official", "1.0.0", "1.1.0", domain.StateAvailable),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	// npm plugins (superpowers, @scope/pkg) have no marketplace and are not checked.
	if calls := run.calls(); len(calls) != 0 {
		t.Fatalf("runner calls = %+v, want none: no git without a .git directory, and never omp", calls)
	}
	if want := []string{"fetch " + officialURL + "##" + manifestRel}; !slices.Equal(rem.calls, want) {
		t.Fatalf("remote calls = %v, want %v", rem.calls, want)
	}
}

func TestOMP_UpdatesCheck_UpToDateByCatalogHash(t *testing.T) {
	a, home, _, _ := updateFixture(t, "")
	local := `{"name": "official", "plugins": []}`
	writeFile(t, filepath.Join(officialDir(home), manifestRel), local)
	a.o.Remote.(*fakeRemote).files[officialURL+"##"+manifestRel] = local
	got := statuses(t, a)
	if want := item(domain.KindMarketplace, "official", sha256Hex([]byte(local)), sha256Hex([]byte(local)), domain.StateUpToDate); got[0] != want {
		t.Fatalf("got %+v, want %+v", got[0], want)
	}
}

// A marketplace that is a git clone is identified by its HEAD commit.
func TestOMP_UpdatesCheck_GitClone(t *testing.T) {
	a, home, _, run := updateFixture(t, upstream)
	dir := officialDir(home)
	writeFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	run.heads[dir] = shaA
	got := statuses(t, a)
	want := item(domain.KindMarketplace, "official", shaA, shaB, domain.StateAvailable)
	if got[0] != want {
		t.Fatalf("got %+v, want %+v", got[0], want)
	}
	calls := run.calls()
	if len(calls) != 1 || calls[0].Path != "git" || !slices.Equal(calls[0].Args, []string{"-C", dir, "rev-parse", "HEAD"}) || calls[0].Timeout <= 0 {
		t.Fatalf("runner calls = %+v, want only git -C %s rev-parse HEAD, with a timeout", calls, dir)
	}
}

// The clone root is found when catalogPath sits in a .omp-plugin directory.
func TestOMP_UpdatesCheck_GitCloneWithOMPCatalog(t *testing.T) {
	a, home, _, run := updateFixture(t, upstream)
	dir := officialDir(home)
	writeFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	cat := filepath.Join(dir, ".omp-plugin", "marketplace.json")
	writeFile(t, cat, `{"name": "official", "plugins": []}`)
	writeFile(t, filepath.Join(home, ".omp", "marketplaces.json"),
		`{"version": 1, "marketplaces": {"official": {"source": {"source": "github", "repo": "owner/official"}, "catalogPath": "`+cat+`"}}}`)
	run.heads[dir] = shaB
	if got := statuses(t, a)[0]; got.State != domain.StateUpToDate || got.Current != shaB {
		t.Fatalf("got %+v, want up to date at %s", got, shaB)
	}
}

// A local-directory marketplace is compared by catalog hash even when it is
// itself a git checkout: its upstream identity is the file, not a commit.
func TestOMP_UpdatesCheck_LocalSourceUsesHash(t *testing.T) {
	a, home, _, run := updateFixture(t, upstream)
	src := filepath.Join(home, "dev", "lm")
	const lm = `{"name": "lm", "plugins": []}`
	writeFile(t, filepath.Join(src, manifestRel), lm)
	writeFile(t, filepath.Join(src, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(home, ".omp", "marketplaces.json"),
		`{"version": 1, "marketplaces": {"lm": {"source": {"source": "directory", "path": "`+src+`"}, "catalogPath": "`+filepath.Join(src, manifestRel)+`"}}}`)
	got := statuses(t, a)
	if want := item(domain.KindMarketplace, "lm", sha256Hex([]byte(lm)), sha256Hex([]byte(lm)), domain.StateUpToDate); got[0] != want {
		t.Fatalf("got %+v, want %+v", got[0], want)
	}
	if calls := run.calls(); len(calls) != 0 {
		t.Fatalf("runner calls = %+v, want none", calls)
	}
}

func TestOMP_UpdatesCheck_LocalIdentityErrors(t *testing.T) {
	a, home, _, run := updateFixture(t, upstream)
	dir := officialDir(home)
	writeFile(t, filepath.Join(dir, ".git", "HEAD"), "x") // rev-parse fails: no head known
	got := statuses(t, a)[0]
	if got.State != domain.StateUnknown || got.Latest != shaB || !strings.Contains(got.Error, "rev-parse") || !strings.Contains(got.Error, dir) {
		t.Fatalf("got %+v, want unknown with the rev-parse error", got)
	}
	if len(run.calls()) != 1 {
		t.Fatalf("calls = %+v", run.calls())
	}

	// A marketplace whose catalog file is gone has no local copy.
	b, _, _, _ := updateFixture(t, upstream)
	if err := os.Remove(filepath.Join(officialDir(b.o.Home), manifestRel)); err != nil {
		t.Fatal(err)
	}
	got = statuses(t, b)[0]
	if got.State != domain.StateUnknown || got.Error == "" {
		t.Fatalf("got %+v, want unknown with an error", got)
	}
}

func TestOMP_UpdatesCheck_ReadErrorFails(t *testing.T) {
	a, home, _, _ := updateFixture(t, upstream)
	writeFile(t, filepath.Join(home, ".omp", "plugins", "installed_plugins.json"), `{"version": 1}`)
	if _, err := a.Updates().Check(context.Background()); err == nil || !strings.Contains(err.Error(), "installed_plugins.json") {
		t.Fatalf("err = %v, want an error naming installed_plugins.json", err)
	}
}
