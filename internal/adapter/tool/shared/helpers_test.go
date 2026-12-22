package shared

import (
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // G505: git object ids are SHA-1, not a security check
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// copyHome copies testdata/home into a fresh temp dir, recreating symlinks
// as symlinks, and returns the new home.
func copyHome(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join("testdata", "home")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, out) //nolint:gosec // G122: copying a checked-in fixture into a fresh temp dir
		case d.IsDir():
			return os.MkdirAll(out, 0o750)
		default:
			b, err := os.ReadFile(p) //nolint:gosec // G304: test fixture
			if err != nil {
				return err
			}
			return os.WriteFile(out, b, 0o600) //nolint:gosec // G703: destination is under t.TempDir()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// runnerFunc adapts a function to execx.Runner for tests that inspect the
// whole Cmd (the execxtest.Fake does not record Timeout).
type runnerFunc func(ctx context.Context, c execx.Cmd) (execx.Result, error)

func (f runnerFunc) Run(ctx context.Context, c execx.Cmd) (execx.Result, error) { return f(ctx, c) }

// recorder is a concurrency-safe runner that records every Cmd and answers
// with reply.
type recorder struct {
	mu    sync.Mutex
	cmds  []execx.Cmd
	reply func(c execx.Cmd) (execx.Result, error)
}

func (r *recorder) Run(_ context.Context, c execx.Cmd) (execx.Result, error) {
	r.mu.Lock()
	r.cmds = append(r.cmds, c)
	r.mu.Unlock()
	if r.reply == nil {
		return execx.Result{}, nil
	}
	return r.reply(c)
}

func (r *recorder) calls() []execx.Cmd {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]execx.Cmd(nil), r.cmds...)
}

// fakeRemote is a concurrency-safe Remote. Keys: LsRemote "url#ref",
// FetchFile "url#ref#path", HTTPGet the URL. Unknown keys give errNoFake. A
// FetchFile call is recorded with " in root" after it unless root is ".".
type fakeRemote struct {
	mu    sync.Mutex
	shas  map[string]string
	files map[string]fakeFile
	http  map[string][]byte
	errs  map[string]error // checked first, by the same keys
	calls []string
}

type fakeFile struct {
	data    []byte
	sha     string
	missing bool // the commit sha exists, the file does not
	link    bool // a symlink: ListTree lists it with no id
}

var errNoFake = errors.New("fake remote: no canned answer")

func (f *fakeRemote) record(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, key)
	if err, ok := f.errs[key]; ok {
		return err
	}
	return nil
}

func (f *fakeRemote) LsRemote(_ context.Context, repoURL, ref string) (string, error) {
	key := repoURL + "#" + ref
	if err := f.record("ls " + key); err != nil {
		return "", err
	}
	if sha, ok := f.shas[key]; ok {
		return sha, nil
	}
	return "", errNoFake
}

func (f *fakeRemote) FetchFile(_ context.Context, repoURL, ref, root, path string) ([]byte, string, error) {
	key := repoURL + "#" + ref + "#" + path
	call := "fetch " + key
	if root != "." {
		call += " in " + root
	}
	if err := f.record(call); err != nil {
		return nil, "", err
	}
	if ff, ok := f.files[key]; ok {
		if ff.missing {
			return nil, ff.sha, fmt.Errorf("%w: %s", domain.ErrNotFound, path)
		}
		return ff.data, ff.sha, nil
	}
	return nil, "", errNoFake
}

// FetchFiles answers from files like FetchFile, by the same keys, leaving
// out paths that are missing, links or have no answer; the commit sha is ref, or
// shaB for HEAD. Its call, and its key in errs, is "fetchfiles
// url#ref#path,path...".
func (f *fakeRemote) FetchFiles(_ context.Context, repoURL, ref string, paths []string) (map[string][]byte, string, error) {
	if err := f.record("fetchfiles " + repoURL + "#" + ref + "#" + strings.Join(paths, ",")); err != nil {
		return nil, "", err
	}
	files := map[string][]byte{}
	for _, p := range paths {
		if ff, ok := f.files[repoURL+"#"+ref+"#"+p]; ok && !ff.missing && !ff.link {
			files[p] = ff.data
		}
	}
	return files, cmp.Or(ref, shaB), nil
}

// ListTree lists the files it has at url#ref under dirs ("." for all), by
// the same keys as FetchFile, with their git object ids; a link has none.
// Its call, and its key in errs, is "listtree url#ref#dir,dir...".
func (f *fakeRemote) ListTree(_ context.Context, repoURL, ref string, dirs []string) (map[string]string, error) {
	if err := f.record("listtree " + repoURL + "#" + ref + "#" + strings.Join(dirs, ",")); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for key, ff := range f.files {
		p, ok := strings.CutPrefix(key, repoURL+"#"+ref+"#")
		if !ok || ff.missing || !underAny(p, dirs) {
			continue
		}
		out[p] = ""
		if !ff.link {
			out[p] = gitBlobID(ff.data)
		}
	}
	return out, nil
}

// underAny reports whether the repository path p is under one of dirs.
func underAny(p string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool { return d == "." || strings.HasPrefix(p, d+"/") })
}

// gitBlobID is the object id git gives a file holding data, computed here
// independently of the code under test.
func gitBlobID(data []byte) string {
	sum := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(data))), data...)) //nolint:gosec // G401: git object ids are SHA-1
	return hex.EncodeToString(sum[:])
}

func (f *fakeRemote) HTTPGet(_ context.Context, url string) ([]byte, error) {
	if err := f.record("get " + url); err != nil {
		return nil, err
	}
	if b, ok := f.http[url]; ok {
		return b, nil
	}
	return nil, errNoFake
}

func (f *fakeRemote) NPMLatest(_ context.Context, pkg string) (string, error) {
	if err := f.record("npm " + pkg); err != nil {
		return "", err
	}
	return "", errNoFake
}

func (f *fakeRemote) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func TestCheckRef(t *testing.T) {
	for _, ref := range []string{"v1", "release/v1.2", "0123456789abcdef0123456789abcdef01234567"} {
		if err := CheckRef(ref); err != nil {
			t.Errorf("CheckRef(%q) = %v, want nil", ref, err)
		}
	}
	bad := []string{"", "-x", "--all", "a b", "a\tb", "a\nb", "a\x00b", "a\xffb",
		"a..b", "a:b", "a~1", "a^", "a*", "a?", "a[b", `a\b`, "a+b"}
	for _, ref := range bad {
		if err := CheckRef(ref); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("CheckRef(%q) = %v, want ErrInvalidArgument", ref, err)
		}
	}
}

// A ref git refuses is refused with the rule it breaks, so the person knows
// what to change.
func TestCheckRef_SaysWhy(t *testing.T) {
	const why = `must not hold ".." or any of : + * ? [ \ ^ ~`
	for _, ref := range []string{"a..b", "v1~1", "a:b"} {
		err := CheckRef(ref)
		if err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), ref) {
			t.Errorf("CheckRef(%q) = %v, want it to name the ref and say %s", ref, err, why)
		}
	}
}

func TestMarketplaceSourceArg(t *testing.T) {
	for _, tc := range []struct {
		src  domain.MarketplaceSource
		want string
		ok   bool
	}{
		{domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"}, "owner/repo", true},
		{domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/a b/c"}, "/a b/c", true},
		{domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/a\u2028b"}, "", false},
		{domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://x/a\u00a0b"}, "", false},
		{domain.MarketplaceSource{Type: domain.SourceGit, Value: "-x"}, "", false},
	} {
		got, err := MarketplaceSourceArg(tc.src)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("MarketplaceSourceArg(%q) = %q, %v", tc.src.Value, got, err)
		}
		if err != nil && !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("err %v is not ErrInvalidArgument", err)
		}
	}
}
