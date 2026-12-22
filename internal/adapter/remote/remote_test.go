package remote_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/remote"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

const sha40 = "0123456789abcdef0123456789abcdef01234567"

func fakeClient(f *execxtest.Fake) *remote.Client {
	return &remote.Client{Runner: f, Git: "git", CacheDir: "/nonexistent-cache"}
}

func TestLsRemote_ParsesSHA(t *testing.T) {
	f := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: sha40 + "\tHEAD\n"}}}}
	got, err := fakeClient(f).LsRemote(context.Background(), "https://example.com/r.git", "")
	if err != nil || got != sha40 {
		t.Fatalf("got %q %v", got, err)
	}
	calls := f.CallLog()
	want := []string{"-c", "protocol.ext.allow=never", "ls-remote", "https://example.com/r.git", "HEAD"}
	if len(calls) != 1 || calls[0].Path != "git" || !slices.Equal(calls[0].Args, want) {
		t.Fatalf("calls = %+v", calls)
	}
	if !slices.Contains(calls[0].Env, "GIT_TERMINAL_PROMPT=0") || !slices.Contains(calls[0].Env, "LC_ALL=C") {
		t.Fatalf("env = %v", calls[0].Env)
	}
}

func TestLsRemote_EmptyOutputNotFound(t *testing.T) {
	f := &execxtest.Fake{}
	_, err := fakeClient(f).LsRemote(context.Background(), "https://example.com/r.git", "v1")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestLsRemote_BadSHA(t *testing.T) {
	f := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: "zzz\tHEAD\n"}}}}
	if _, err := fakeClient(f).LsRemote(context.Background(), "https://example.com/r.git", ""); err == nil {
		t.Fatal("want error")
	}
}

func TestURLAllowlist(t *testing.T) {
	cases := []struct {
		url string
		ok  bool
	}{
		{"https://github.com/a/b.git", true},
		{"http://example.com/r", true},
		{"ssh://git@host/r.git", true},
		{"git://host/r.git", true},
		{"file:///tmp/repo", true},
		{"git@github.com:a/b.git", true},
		{"ext::sh -c id", false},
		{"fd::17", false},
		{"foo::bar", false},
		{"-uhttps://x", false},
		{"/abs/path", false},
		{"relative", false},
		{"", false},
		{"EXT::sh -c id", false},
		{"file::x", false},
		{"ssh://-oProxyCommand=x/y", false},
		{"ssh:///nohost", false},
		{"git@-oProxy:x", false},
		{"HTTPS://x/y.git", false},
	}
	for _, tc := range cases {
		f := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: sha40 + "\tHEAD\n"}}}}
		_, err := fakeClient(f).LsRemote(context.Background(), tc.url, "")
		if tc.ok && err != nil {
			t.Errorf("%q: unexpected %v", tc.url, err)
		}
		if !tc.ok {
			if !errors.Is(err, domain.ErrInvalidArgument) {
				t.Errorf("%q: want ErrInvalidArgument, got %v", tc.url, err)
			}
			if len(f.CallLog()) != 0 {
				t.Errorf("%q: git was run", tc.url)
			}
		}
	}
}

func TestBadRefRejected(t *testing.T) {
	for _, ref := range []string{"-x", "a:b", "+x", "*", "a?", "a[b", "a\\b", "a^", "a~1", "a..b", "a b", "a\nb", "a\x00b", "a\tb"} {
		f := &execxtest.Fake{}
		_, err := fakeClient(f).LsRemote(context.Background(), "https://example.com/r.git", ref)
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("ref %q: got %v", ref, err)
		}
		_, _, err = fakeClient(f).FetchFile(context.Background(), "https://example.com/r.git", ref, ".", "a.json")
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("fetch ref %q: got %v", ref, err)
		}
	}
}

func TestFetchFile_BadPath(t *testing.T) {
	for _, p := range []string{"", "/etc/passwd", "../x", "a/../../x", "-x", "a/../b"} {
		f := &execxtest.Fake{}
		_, _, err := fakeClient(f).FetchFile(context.Background(), "https://example.com/r.git", "", ".", p)
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("path %q: got %v", p, err)
		}
	}
}

func gitEnv() []string {
	return append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...) //nolint:gosec // test helper, fixed binary
	cmd.Dir = dir
	cmd.Env = gitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func localRepo(t *testing.T) (url, sha string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	runGit(t, dir, "init", "--quiet")
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude-plugin", "marketplace.json"), []byte(`{"name":"m"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--quiet", "-m", "init")
	return "file://" + dir, runGit(t, dir, "rev-parse", "HEAD")
}

func osClient(t *testing.T) *remote.Client {
	return &remote.Client{Runner: execx.OSRunner{}, Git: "git", CacheDir: t.TempDir()}
}

func TestFetchFile_LocalRepo(t *testing.T) {
	url, sha := localRepo(t)
	c := osClient(t)
	got, gotSHA, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"name":"m"}` || gotSHA != sha {
		t.Fatalf("got %q %q want sha %q", got, gotSHA, sha)
	}
	// second call reuses the cache dir
	if _, _, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json"); err != nil {
		t.Fatal(err)
	}
	ls, err := c.LsRemote(context.Background(), url, "")
	if err != nil || ls != sha {
		t.Fatalf("ls-remote %q %v", ls, err)
	}
}

// An annotated tag is an object of its own: what FetchFile and FetchFiles
// return for it must be the commit it points to, which is what a tool checks
// out, or the update check would never see the two match.
func TestFetchFile_AnnotatedTagGivesTheCommit(t *testing.T) {
	url, sha := localRepo(t)
	dir := strings.TrimPrefix(url, "file://")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "tag", "-a", "v1", "-m", "v1")
	if tagObj := runGit(t, dir, "rev-parse", "v1"); tagObj == sha {
		t.Fatalf("tag v1 is not annotated: %s", tagObj)
	}
	c := osClient(t)
	_, gotSHA, err := c.FetchFile(context.Background(), url, "v1", ".", ".claude-plugin/marketplace.json")
	if err != nil {
		t.Fatal(err)
	}
	if gotSHA != sha {
		t.Errorf("FetchFile sha = %s, want the commit %s", gotSHA, sha)
	}
	_, gotSHA, err = osClient(t).FetchFiles(context.Background(), url, "v1", []string{".claude-plugin/marketplace.json"})
	if err != nil {
		t.Fatal(err)
	}
	if gotSHA != sha {
		t.Errorf("FetchFiles sha = %s, want the commit %s", gotSHA, sha)
	}
}

// LsRemote, like FetchFile, gives the commit an annotated tag points to, not
// the tag object, which is what an installed plugin's commit is compared with.
func TestLsRemote_AnnotatedTagGivesTheCommit(t *testing.T) {
	url, sha := localRepo(t)
	dir := strings.TrimPrefix(url, "file://")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "tag", "-a", "v1", "-m", "v1")
	runGit(t, dir, "tag", "plain")
	c := osClient(t)
	for _, ref := range []string{"v1", "refs/tags/v1", "plain"} {
		got, err := c.LsRemote(context.Background(), url, ref)
		if err != nil || got != sha {
			t.Errorf("LsRemote(%q) = %q, %v; want the commit %s", ref, got, err, sha)
		}
	}
}

// When a name matches a branch and an annotated tag, LsRemote keeps the ref
// git lists first, the branch, and peels only that ref's own tag.
func TestLsRemote_BranchBeforeTagOfTheSameName(t *testing.T) {
	url, tagged := localRepo(t)
	dir := strings.TrimPrefix(url, "file://")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "tag", "-a", "v1", "-m", "v1")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--quiet", "--allow-empty", "-m", "next")
	runGit(t, dir, "branch", "v1")
	branch := runGit(t, dir, "rev-parse", "refs/heads/v1")
	if branch == tagged {
		t.Fatal("branch v1 and tag v1 point to the same commit")
	}
	got, err := osClient(t).LsRemote(context.Background(), url, "v1")
	if err != nil || got != branch {
		t.Fatalf("LsRemote(v1) = %q, %v; want the branch %s", got, err, branch)
	}
}

// FetchFile downloads the one file it reads, not the rest of the commit, and
// keeps the repository URL, which may carry credentials, off the disk.
func TestFetchFile_DownloadsOnlyTheFile(t *testing.T) {
	url, _ := localRepo(t)
	src := strings.TrimPrefix(url, "file://")
	if err := os.WriteFile(filepath.Join(src, "big.bin"), []byte(strings.Repeat("x", 1<<16)), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, src, "add", ".")
	runGit(t, src, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--quiet", "-m", "big")
	runGit(t, src, "config", "uploadpack.allowFilter", "true")
	runGit(t, src, "config", "uploadpack.allowAnySHA1InWant", "true")
	c := osClient(t)
	got, _, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json")
	if err != nil || string(got) != `{"name":"m"}` {
		t.Fatalf("got %q %v", got, err)
	}
	gitDirs, _ := filepath.Glob(filepath.Join(c.CacheDir, "*", ".git"))
	if len(gitDirs) != 1 {
		t.Fatalf("cache repositories = %v, want one", gitDirs)
	}
	repo := filepath.Dir(gitDirs[0])
	missing := runGit(t, repo, "rev-list", "--objects", "--missing=print", "FETCH_HEAD")
	if big := runGit(t, src, "rev-parse", "HEAD:big.bin"); !strings.Contains(missing, "?"+big) {
		t.Errorf("big.bin (%s) was downloaded; objects:\n%s", big, missing)
	}
	if got := runGit(t, repo, "cat-file", "-t", runGit(t, src, "rev-parse", "HEAD:.claude-plugin/marketplace.json")); got != "blob" {
		t.Errorf("the file read is not in the cache: %q", got)
	}
	cfg, err := os.ReadFile(filepath.Join(repo, ".git", "config")) //nolint:gosec // G304: the test's own temp cache
	if err != nil || strings.Contains(string(cfg), src) {
		t.Errorf("cache config holds the repository url (%v):\n%s", err, cfg)
	}
}

// A git killed mid-fetch, as at the timeout, leaves its lock files in the
// cache repository. FetchFile holds its own lock on that repository, so any
// git lock it finds is stale: it clears them instead of failing every call.
func TestFetchFile_ClearsStaleGitLocks(t *testing.T) {
	url, _ := localRepo(t)
	c := osClient(t)
	if _, _, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json"); err != nil {
		t.Fatal(err)
	}
	gitDirs, _ := filepath.Glob(filepath.Join(c.CacheDir, "*", ".git"))
	if len(gitDirs) != 1 {
		t.Fatalf("cache repositories = %v, want one", gitDirs)
	}
	if err := os.WriteFile(filepath.Join(gitDirs[0], "shallow.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json"); err != nil {
		t.Fatalf("fetch after a stale lock: %v", err)
	}
}

// recordingRunner runs commands on the host and records them.
type recordingRunner struct {
	mu   sync.Mutex
	cmds []execx.Cmd
	// before, when set, runs before each command and may fail it.
	before func(execx.Cmd) error
}

func (r *recordingRunner) Run(ctx context.Context, c execx.Cmd) (execx.Result, error) {
	r.mu.Lock()
	r.cmds = append(r.cmds, c)
	before := r.before
	r.mu.Unlock()
	if before != nil {
		if err := before(c); err != nil {
			return execx.Result{}, err
		}
	}
	return execx.OSRunner{}.Run(ctx, c)
}

func hasArgs(args []string, want ...string) bool {
	for i := range args {
		if slices.Equal(args[i:min(i+len(want), len(args))], want) {
			return true
		}
	}
	return false
}

// Git may run maintenance in a detached process after a fetch, which could
// still hold a lock when the next FetchFile clears stale ones. Every git
// FetchFile runs keeps maintenance in the foreground, within its own lock.
func TestFetchFile_KeepsMaintenanceInTheForeground(t *testing.T) {
	url, _ := localRepo(t)
	run := &recordingRunner{}
	c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir()}
	if _, _, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json"); err != nil {
		t.Fatal(err)
	}
	if len(run.cmds) == 0 {
		t.Fatal("no git command ran")
	}
	for _, cmd := range run.cmds {
		if !hasArgs(cmd.Args, "-c", "gc.autoDetach=false") || !hasArgs(cmd.Args, "-c", "maintenance.autoDetach=false") {
			t.Errorf("git %v may detach maintenance", cmd.Args)
		}
	}
}

// The timeout bounds FetchFile's own git work: time spent waiting for another
// call on the same repository does not count against it.
func TestFetchFile_TimeoutStartsWithTheLock(t *testing.T) {
	url, _ := localRepo(t)
	entered, hold := make(chan struct{}), 600*time.Millisecond
	var once sync.Once
	run := &recordingRunner{before: func(c execx.Cmd) error {
		if !slices.Contains(c.Args, "fetch") {
			return nil
		}
		first := false
		once.Do(func() { first = true })
		if !first {
			return nil
		}
		close(entered)
		time.Sleep(hold) // a slow fetch that holds the repository
		return errors.New("slow fetch failed")
	}}
	c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir(), Timeout: 400 * time.Millisecond}
	go func() { _, _, _ = c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json") }()
	<-entered
	got, _, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json")
	if err != nil || string(got) != `{"name":"m"}` {
		t.Fatalf("second call after waiting %v for the first: %q %v", hold, got, err)
	}
}

// A path missing at an existing commit is told apart from a missing ref by
// the commit sha returned with the error.
func TestFetchFile_MissingPathNotFound(t *testing.T) {
	url, sha := localRepo(t)
	_, gotSHA, err := osClient(t).FetchFile(context.Background(), url, "", ".", "nope.json")
	if !errors.Is(err, domain.ErrNotFound) || gotSHA != sha {
		t.Fatalf("got sha %q, %v; want sha %q with a not-found error", gotSHA, err, sha)
	}
}

func TestFetchFile_Concurrent(t *testing.T) {
	url, _ := localRepo(t)
	c := osClient(t)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _, err := c.FetchFile(context.Background(), url, "", ".", ".claude-plugin/marketplace.json")
			if err == nil && string(b) != `{"name":"m"}` {
				err = errors.New("bad content")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestNPMLatest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/@scope/pkg/latest" && r.URL.Path != "/@scope/pkg/latest" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			http.Error(w, "accept", 400)
			return
		}
		_, _ = w.Write([]byte(`{"version":"1.2.3"}`))
	}))
	defer srv.Close()
	c := &remote.Client{NPMRegistry: srv.URL + "/"}
	got, err := c.NPMLatest(context.Background(), "@scope/pkg")
	if err != nil || got != "1.2.3" {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestNPMLatest_Unscoped(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"version":"0.1.0"}`))
	}))
	defer srv.Close()
	c := &remote.Client{NPMRegistry: srv.URL}
	if got, err := c.NPMLatest(context.Background(), "left-pad"); err != nil || got != "0.1.0" || path != "/left-pad/latest" {
		t.Fatalf("got %q %v path %q", got, err, path)
	}
}

func TestNPMLatest_InvalidName(t *testing.T) {
	c := &remote.Client{NPMRegistry: "http://127.0.0.1:1"}
	for _, n := range []string{"", "../x", "A", "a b", "@s/", "a/b", "@s/a/b", "-x/../y", strings.Repeat("a", 215)} {
		if _, err := c.NPMLatest(context.Background(), n); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("%q: got %v", n, err)
		}
	}
}

func TestNPMLatest_EmptyVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	if _, err := (&remote.Client{NPMRegistry: srv.URL}).NPMLatest(context.Background(), "x"); err == nil {
		t.Fatal("want error")
	}
}

func TestHTTPGet_OK(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	got, err := (&remote.Client{}).HTTPGet(context.Background(), srv.URL)
	if err != nil || string(got) != "hello" || ua != "artio" {
		t.Fatalf("got %q %v ua %q", got, err, ua)
	}
}

func TestHTTPGet_Non200Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }))
	defer srv.Close()
	_, err := (&remote.Client{}).HTTPGet(context.Background(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("got %v", err)
	}
}

func TestHTTPGet_OverLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 5<<20+1))
	}))
	defer srv.Close()
	if _, err := (&remote.Client{}).HTTPGet(context.Background(), srv.URL); err == nil {
		t.Fatal("want error")
	}
}

func TestHTTPGet_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	_, err := (&remote.Client{Timeout: 100 * time.Millisecond}).HTTPGet(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("want error")
	}
}

func TestGitHubURL(t *testing.T) {
	if got := remote.GitHubURL("a/b"); got != "https://github.com/a/b.git" {
		t.Fatal(got)
	}
}

func TestErrors_RedactCredentials(t *testing.T) {
	const u = "https://user:s3cr3t@example.com/r.git" //nolint:gosec // fake credential for redaction test
	exitErr := &execx.ExitError{
		Cmd: []string{"git", "ls-remote", u, "HEAD"}, ExitCode: 128,
		Stderr: "fatal: unable to access '" + u + "': denied\n",
	}
	for name, call := range map[string]func(*remote.Client) error{
		"ls-remote": func(c *remote.Client) error { _, err := c.LsRemote(context.Background(), u, ""); return err },
		"fetch": func(c *remote.Client) error {
			_, _, err := c.FetchFile(context.Background(), u, "", ".", "a.json")
			return err
		},
	} {
		f := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Err: exitErr}, {Err: exitErr}, {Err: exitErr}}}
		c := &remote.Client{Runner: f, CacheDir: t.TempDir()}
		err := call(c)
		if err == nil || strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// invalid URL errors and HTTP errors are redacted too
	_, err := fakeClient(&execxtest.Fake{}).LsRemote(context.Background(), "ftp://user:s3cr3t@h/x", "")
	if err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("invalid url err = %v", err)
	}
	_, err = (&remote.Client{Timeout: time.Second}).HTTPGet(context.Background(), "http://user:s3cr3t@127.0.0.1:1/x")
	if err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("http err = %v", err)
	}
}

func TestFetchFile_MissingRefNotFound(t *testing.T) {
	url, _ := localRepo(t)
	_, gotSHA, err := osClient(t).FetchFile(context.Background(), url, "no-such-branch", ".", "x.json")
	if !errors.Is(err, domain.ErrNotFound) || gotSHA != "" {
		t.Fatalf("got sha %q, %v; want no sha with a not-found error", gotSHA, err)
	}
}

// Only a file is read: a directory is not found, at the commit returned.
func TestFetchFile_DirectoryNotFound(t *testing.T) {
	url, sha := pluginsRepo(t)
	got, gotSHA, err := osClient(t).FetchFile(context.Background(), url, "", ".", ".claude-plugin")
	if !errors.Is(err, domain.ErrNotFound) || gotSHA != sha || got != nil {
		t.Errorf("got %q at %q, %v; want not found at %s", got, gotSHA, err, sha)
	}
}

func TestMisconfigured(t *testing.T) {
	if _, err := (&remote.Client{}).LsRemote(context.Background(), "https://h/r", ""); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Errorf("nil runner: %v", err)
	}
	c := &remote.Client{Runner: &execxtest.Fake{}}
	if _, _, err := c.FetchFile(context.Background(), "https://h/r", "", ".", "a"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Errorf("empty cache dir: %v", err)
	}
}

// pluginsRepo is localRepo plus two plugin manifests, a directory with no
// manifest, a large file, a symlink and a file whose name looks like a
// wildcard, served with partial-clone support.
func pluginsRepo(t *testing.T) (url, sha string) {
	t.Helper()
	url, _ = localRepo(t)
	src := strings.TrimPrefix(url, "file://")
	for p, body := range map[string]string{
		"plugins/a/.claude-plugin/plugin.json": `{"version":"1.0.0"}`,
		"plugins/b/.claude-plugin/plugin.json": `{"version":"2.0.0"}`,
		"plugins/c/README.md":                  "no manifest",
		"plugins/*/x.json":                     "a name, not a pattern",
		"big.bin":                              strings.Repeat("x", 1<<16),
	} {
		if err := os.MkdirAll(filepath.Join(src, filepath.Dir(p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, p), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("a/.claude-plugin/plugin.json", filepath.Join(src, "plugins", "link.json")); err != nil {
		t.Fatal(err)
	}
	runGit(t, src, "add", ".")
	runGit(t, src, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--quiet", "-m", "plugins")
	runGit(t, src, "config", "uploadpack.allowFilter", "true")
	runGit(t, src, "config", "uploadpack.allowAnySHA1InWant", "true")
	return url, runGit(t, src, "rev-parse", "HEAD")
}

// fetches splits the recorded git fetches into commit fetches and file
// (blob) downloads.
func fetches(cmds []execx.Cmd) (commits, files int) {
	for _, c := range cmds {
		switch {
		case !slices.Contains(c.Args, "fetch"):
		case slices.Contains(c.Args, "--depth"):
			commits++
		default:
			files++
		}
	}
	return commits, files
}

// FetchFiles reads many files of one commit with one fetch for the commit
// and one download for all their content, leaving out what is not a file.
func TestFetchFiles_ReadsFilesWithOneDownload(t *testing.T) {
	url, sha := pluginsRepo(t)
	run := &recordingRunner{}
	c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir()}
	got, gotSHA, err := c.FetchFiles(context.Background(), url, "", []string{
		"plugins/a/.claude-plugin/plugin.json",
		"plugins/b/.claude-plugin/plugin.json",
		"plugins/missing/.claude-plugin/plugin.json",
		"plugins/c",
		"plugins/*/.claude-plugin/plugin.json",
		":(foo)plugins/a/.claude-plugin/plugin.json",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"plugins/a/.claude-plugin/plugin.json": `{"version":"1.0.0"}`,
		"plugins/b/.claude-plugin/plugin.json": `{"version":"2.0.0"}`,
	}
	if gotSHA != sha || len(got) != len(want) {
		t.Fatalf("got %d files at %s, want %d at %s: %q", len(got), gotSHA, len(want), sha, got)
	}
	for p, body := range want {
		if string(got[p]) != body {
			t.Errorf("%s = %q, want %q", p, got[p], body)
		}
	}
	if commits, files := fetches(run.cmds); commits != 1 || files != 1 {
		t.Errorf("fetched the commit %d times and file content %d times, want once each", commits, files)
	}
	if n := contentReads(run.cmds); n != 1 {
		t.Errorf("read file content with %d git processes, want one", n)
	}
	assertForegroundMaintenance(t, run.cmds)
	gitDirs, _ := filepath.Glob(filepath.Join(c.CacheDir, "*", ".git"))
	if len(gitDirs) != 1 {
		t.Fatalf("cache repositories = %v, want one", gitDirs)
	}
	src := strings.TrimPrefix(url, "file://")
	cfg, err := os.ReadFile(filepath.Join(gitDirs[0], "config")) //nolint:gosec // G304: the test's own temp cache
	if err != nil || strings.Contains(string(cfg), src) {
		t.Errorf("cache config holds the repository url (%v):\n%s", err, cfg)
	}
	missing := runGit(t, filepath.Dir(gitDirs[0]), "rev-list", "--objects", "--missing=print", sha)
	if big := runGit(t, src, "rev-parse", "HEAD:big.bin"); !strings.Contains(missing, "?"+big) {
		t.Errorf("big.bin (%s) was downloaded; objects:\n%s", big, missing)
	}
}

// A commit is immutable: asked for by its sha and already in the cache, it
// is not fetched again, and only file content not yet cached is downloaded.
func TestFetchFiles_ReusesACachedCommit(t *testing.T) {
	url, _ := pluginsRepo(t)
	run := &recordingRunner{}
	c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir()}
	a, b := "plugins/a/.claude-plugin/plugin.json", "plugins/b/.claude-plugin/plugin.json"
	_, sha, err := c.FetchFiles(context.Background(), url, "", []string{a})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][2]int{{0, 1}, {0, 0}} {
		run.cmds = nil
		got, gotSHA, err := c.FetchFiles(context.Background(), url, sha, []string{a, b})
		if err != nil || gotSHA != sha || string(got[b]) != `{"version":"2.0.0"}` || string(got[a]) != `{"version":"1.0.0"}` {
			t.Fatalf("call %d: got %q at %s, %v", i+2, got, gotSHA, err)
		}
		if commits, files := fetches(run.cmds); commits != want[0] || files != want[1] {
			t.Errorf("call %d fetched the commit %d times and file content %d times, want %d and %d", i+2, commits, files, want[0], want[1])
		}
		assertForegroundMaintenance(t, run.cmds)
	}
}

// contentReads counts the recorded git commands that read file content.
func contentReads(cmds []execx.Cmd) int {
	n := 0
	for _, c := range cmds {
		if slices.Contains(c.Args, "cat-file") && (slices.Contains(c.Args, "blob") || slices.Contains(c.Args, "--batch")) {
			n++
		}
	}
	return n
}

// A file over the limit for one file, or files that together pass the
// limit for one read, fail the read before any content is read, naming
// what is too large. A read at the limits succeeds.
func TestFetchFiles_RefusesWhatIsTooLarge(t *testing.T) {
	url, _ := pluginsRepo(t)
	a, b := "plugins/a/.claude-plugin/plugin.json", "plugins/b/.claude-plugin/plugin.json" // 19 bytes each
	for _, tc := range []struct {
		name       string
		file, read int64
		paths      []string
		want       string
	}{
		{"one file", 1000, 0, []string{a, "big.bin"}, "big.bin is 64 KiB, more than the 1000 bytes artio reads from one file"},
		{"together", 0, 37, []string{a, b}, "the files read together are 38 bytes, more than the 37 bytes artio reads at once"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := &recordingRunner{}
			c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir(), MaxFileBytes: tc.file, MaxReadBytes: tc.read}
			files, sha, err := c.FetchFiles(context.Background(), url, "", tc.paths)
			if err == nil || !strings.Contains(err.Error(), tc.want) || files != nil || sha != "" {
				t.Fatalf("got %q at %q, %v; want no files and an error containing %q", files, sha, err, tc.want)
			}
			if n := contentReads(run.cmds); n != 0 {
				t.Errorf("read file content with %d git processes before refusing", n)
			}
		})
	}
	c := &remote.Client{Runner: execx.OSRunner{}, Git: "git", CacheDir: t.TempDir(), MaxFileBytes: 19, MaxReadBytes: 38}
	if files, _, err := c.FetchFiles(context.Background(), url, "", []string{a, b}); err != nil || len(files) != 2 {
		t.Fatalf("at the limits: got %q, %v", files, err)
	}
}

// tamperRunner runs git, then lets tamper change the output of the command
// that reads file content.
type tamperRunner struct {
	tamper func(stdout string) string
}

func (r tamperRunner) Run(ctx context.Context, c execx.Cmd) (execx.Result, error) {
	res, err := execx.OSRunner{}.Run(ctx, c)
	if err == nil && slices.Contains(c.Args, "--batch") {
		res.Stdout = r.tamper(res.Stdout)
	}
	return res, err
}

// Content git reports with the wrong size, or without the newline after
// it, is refused rather than read short or long.
func TestFetchFiles_RefusesGarbledContent(t *testing.T) {
	url, _ := pluginsRepo(t)
	a := "plugins/a/.claude-plugin/plugin.json" // 19 bytes
	for name, tamper := range map[string]func(string) string{
		"size off by one": func(out string) string { return strings.Replace(out, " blob 19\n", " blob 20\n", 1) },
		"no newline":      func(out string) string { return strings.TrimSuffix(out, "\n") + "x" },
	} {
		t.Run(name, func(t *testing.T) {
			c := &remote.Client{Runner: tamperRunner{tamper}, Git: "git", CacheDir: t.TempDir()}
			files, _, err := c.FetchFiles(context.Background(), url, "", []string{a})
			if err == nil || !strings.Contains(err.Error(), "unexpected output") || files != nil {
				t.Fatalf("got %q, %v; want an unexpected-output error", files, err)
			}
		})
	}
}

// Without limits set, a file is read up to 5 MiB, the limit for an HTTP
// body too, and FetchFile keeps to it.
func TestFetchFile_DefaultFileLimit(t *testing.T) {
	url, _ := localRepo(t)
	src := strings.TrimPrefix(url, "file://")
	for name, n := range map[string]int{"max.bin": 5 << 20, "over.bin": 5<<20 + 1} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(strings.Repeat("x", n)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, src, "add", ".")
	runGit(t, src, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--quiet", "-m", "large")
	c := osClient(t)
	if got, _, err := c.FetchFile(context.Background(), url, "", ".", "max.bin"); err != nil || len(got) != 5<<20 {
		t.Fatalf("max.bin: got %d bytes, %v", len(got), err)
	}
	_, _, err := c.FetchFile(context.Background(), url, "", ".", "over.bin")
	if want := "over.bin is 5242881 bytes, more than the 5 MiB artio reads from one file"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("over.bin: got %v, want an error containing %q", err, want)
	}
}

// assertForegroundMaintenance fails for a git command that could run
// maintenance in a detached process.
func assertForegroundMaintenance(t *testing.T, cmds []execx.Cmd) {
	t.Helper()
	if len(cmds) == 0 {
		t.Error("no git command ran")
	}
	for _, cmd := range cmds {
		if !hasArgs(cmd.Args, "-c", "gc.autoDetach=false") || !hasArgs(cmd.Args, "-c", "maintenance.autoDetach=false") {
			t.Errorf("git %v may detach maintenance", cmd.Args)
		}
	}
}

func TestFetchFiles_MissingRefNotFound(t *testing.T) {
	url, _ := pluginsRepo(t)
	_, gotSHA, err := osClient(t).FetchFiles(context.Background(), url, "no-such-branch", []string{"x.json"})
	if !errors.Is(err, domain.ErrNotFound) || gotSHA != "" {
		t.Fatalf("got sha %q, %v; want no sha with a not-found error", gotSHA, err)
	}
}

func TestFetchFiles_BadPath(t *testing.T) {
	for _, p := range []string{"../x.json", "/etc/passwd", "-x.json", "", "./x.json", "a//x.json", "a/"} {
		_, _, err := fakeClient(&execxtest.Fake{}).FetchFiles(context.Background(), "https://github.com/a/b.git", "", []string{"ok.json", p})
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("path %q: got %v", p, err)
		}
	}
}

func TestListTree_ListsFilesUnderDirectories(t *testing.T) {
	url, sha := pluginsRepo(t)
	src := strings.TrimPrefix(url, "file://")
	id := func(p string) string { return runGit(t, src, "rev-parse", sha+":"+p) }
	run := &recordingRunner{}
	c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir()}
	// "plugins/*" is a directory's name, not a pattern, and ":(top)plugins/b"
	// one more name, not pathspec magic.
	got, err := c.ListTree(context.Background(), url, sha, []string{"plugins/a", "plugins/*", "plugins/missing", "plugins/c", ":(top)plugins/b"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"plugins/a/.claude-plugin/plugin.json": id("plugins/a/.claude-plugin/plugin.json"),
		"plugins/*/x.json":                     id("plugins/*/x.json"),
		"plugins/c/README.md":                  id("plugins/c/README.md"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if commits, files := fetches(run.cmds); commits != 1 || files != 0 {
		t.Errorf("fetched the commit %d times and file content %d times, want once and never", commits, files)
	}
	assertForegroundMaintenance(t, run.cmds)

	// The commit is cached now: listing again fetches nothing.
	run.cmds = nil
	if _, err := c.ListTree(context.Background(), url, sha, []string{"plugins/b"}); err != nil {
		t.Fatal(err)
	}
	if commits, files := fetches(run.cmds); commits != 0 || files != 0 {
		t.Errorf("second listing fetched the commit %d times and file content %d times, want neither", commits, files)
	}
}

func TestListTree_MarksWhatIsNotAPlainFile(t *testing.T) {
	url, sha := pluginsRepo(t)
	got, err := osClient(t).ListTree(context.Background(), url, sha, []string{"plugins"})
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := got["plugins/link.json"]; !ok || id != "" {
		t.Errorf("plugins/link.json = %q (listed %v), want listed with no id: it is a symlink", id, ok)
	}
	if len(got) != 5 {
		t.Errorf("got %d entries under plugins, want 5: %v", len(got), got)
	}
}

func TestListTree_RootListsEverything(t *testing.T) {
	url, sha := pluginsRepo(t)
	got, err := osClient(t).ListTree(context.Background(), url, sha, []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".claude-plugin/marketplace.json", "big.bin", "plugins/a/.claude-plugin/plugin.json", "plugins/link.json"} {
		if _, ok := got[p]; !ok {
			t.Errorf("%s is not listed", p)
		}
	}
	if len(got) != 7 {
		t.Errorf("got %d entries %v, want the whole tree's 7", len(got), got)
	}
}

func TestListTree_NoDirectoriesListsNothing(t *testing.T) {
	fake := &execxtest.Fake{}
	got, err := fakeClient(fake).ListTree(context.Background(), "https://github.com/a/b.git", "", nil)
	if err != nil || len(got) != 0 || len(fake.Calls) != 0 {
		t.Fatalf("got %v, %v after %d git calls; want nothing, without git", got, err, len(fake.Calls))
	}
}

func TestListTree_MissingRefNotFound(t *testing.T) {
	url, _ := pluginsRepo(t)
	if _, err := osClient(t).ListTree(context.Background(), url, "no-such-branch", []string{"plugins"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("got %v, want a not-found error", err)
	}
}

func TestListTree_BadPath(t *testing.T) {
	for _, p := range []string{"../x", "/etc", "-x", "", "./plugins", "a//b", "a/"} {
		_, err := fakeClient(&execxtest.Fake{}).ListTree(context.Background(), "https://github.com/a/b.git", "", []string{"plugins", p})
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("path %q: got %v", p, err)
		}
	}
}
