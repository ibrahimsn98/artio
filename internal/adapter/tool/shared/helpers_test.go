package shared

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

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
