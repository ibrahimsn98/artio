package fsx

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gofrs/flock"
)

func write(t *testing.T, p string, b []byte, m os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, b, m); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, m); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: test helper
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWriteFileAtomic_KeepsMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.json")
	write(t, p, []byte("old"), 0o600)
	if err := WriteFileAtomic(p, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
	if string(read(t, p)) != "new" {
		t.Fatal("content")
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Fatalf("leftover temp files: %v", ents)
	}
}

func TestWriteFileAtomic_NewUsesPerm(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := WriteFileAtomic(p, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
}

func TestWriteFileAtomic_FollowsSymlink(t *testing.T) {
	d := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, "real"), 0o750); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(d, "real", "file.json")
	write(t, target, []byte("old"), 0o600)
	link := filepath.Join(d, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(link, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(link)
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link not a symlink: %v %v", st, err)
	}
	if string(read(t, target)) != "new" {
		t.Fatal("target not updated")
	}
}

func TestBackup_Overwrites(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	write(t, p, []byte("one"), 0o644)
	bak, err := Backup(p)
	if err != nil || bak != p+".artio.bak" {
		t.Fatalf("%q %v", bak, err)
	}
	write(t, p, []byte("two"), 0o644)
	if _, err := Backup(p); err != nil {
		t.Fatal(err)
	}
	if string(read(t, bak)) != "two" {
		t.Fatal("not overwritten")
	}
}

func TestBackup_MissingSource(t *testing.T) {
	bak, err := Backup(filepath.Join(t.TempDir(), "nope"))
	if bak != "" || err != nil {
		t.Fatalf("%q %v", bak, err)
	}
}

func TestBackup_KeepsMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	write(t, p, []byte("secret"), 0o600)
	bak, err := Backup(p)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(bak)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("bak mode = %v", st.Mode().Perm())
	}
}

func TestBackup_SymlinkBesideLink(t *testing.T) {
	d := t.TempDir()
	target := filepath.Join(d, "target")
	write(t, target, []byte("data"), 0o600)
	link := filepath.Join(d, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	bak, err := Backup(link)
	if err != nil || bak != link+".artio.bak" {
		t.Fatalf("%q %v", bak, err)
	}
	if string(read(t, bak)) != "data" {
		t.Fatal("content")
	}
}

func TestEditFile_ConflictWhenChanged(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	write(t, p, []byte("a"), 0o644)
	err := EditFile(p, EditOptions{}, func(_ []byte) ([]byte, error) {
		write(t, p, []byte("sneaky"), 0o644)
		return []byte("b"), nil
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if string(read(t, p)) != "sneaky" {
		t.Fatal("clobbered")
	}
}

func TestEditFile_ParseErrorWritesNothing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	write(t, p, []byte("{bad"), 0o644)
	perr := &ParseError{Path: p, Err: errors.New("boom")}
	err := EditFile(p, EditOptions{}, func([]byte) ([]byte, error) { return nil, perr })
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v", err)
	}
	if string(read(t, p)) != "{bad" {
		t.Fatal("modified")
	}
	if _, err := os.Stat(p + ".artio.bak"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("bak exists")
	}
}

func TestEditFile_WritesAndBacksUp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	write(t, p, []byte("a"), 0o600)
	if err := EditFile(p, EditOptions{}, func([]byte) ([]byte, error) { return []byte("b"), nil }); err != nil {
		t.Fatal(err)
	}
	if string(read(t, p)) != "b" || string(read(t, p+".artio.bak")) != "a" {
		t.Fatal("content/backup")
	}
}

func TestEditFile_MissingNoCreate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	err := EditFile(p, EditOptions{}, func(o []byte) ([]byte, error) { return o, nil })
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
}

func TestEditFile_CreatesWhenMissing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "dir", "f")
	var seen []byte
	err := EditFile(p, EditOptions{CreateIfMissing: []byte("{}")}, func(old []byte) ([]byte, error) {
		seen = old
		return []byte(`{"a":1}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(seen) != "{}" || string(read(t, p)) != `{"a":1}` {
		t.Fatal("content")
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
	if _, err := os.Stat(p + ".artio.bak"); err == nil {
		t.Fatal("bak created")
	}
}

func TestEditFile_CreateConflictWhenAppears(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	err := EditFile(p, EditOptions{CreateIfMissing: []byte("{}")}, func([]byte) ([]byte, error) {
		write(t, p, []byte("theirs"), 0o644)
		return []byte("mine"), nil
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if string(read(t, p)) != "theirs" {
		t.Fatal("clobbered")
	}
}

func TestEditFile_NoopWritesNothing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	write(t, p, []byte("same"), 0o644)
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p, past, past); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(t.TempDir(), "l.lock")
	err := EditFile(p, EditOptions{LockPath: lock}, func(o []byte) ([]byte, error) { return bytes.Clone(o), nil })
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if !st.ModTime().Equal(past) {
		t.Fatal("mtime changed")
	}
	if _, err := os.Stat(p + ".artio.bak"); err == nil {
		t.Fatal("bak created")
	}
	if _, err := os.Stat(lock); err == nil {
		t.Fatal("lock taken for no-op")
	}
}

func TestEditFile_TakesLock(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "f")
	write(t, p, []byte("a"), 0o644)
	lp := filepath.Join(d, "f.lock")
	fl := flock.New(lp)
	if err := fl.Lock(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- EditFile(p, EditOptions{LockPath: lp}, func([]byte) ([]byte, error) { return []byte("b"), nil })
	}()
	select {
	case err := <-done:
		t.Fatalf("returned while lock held: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := fl.Unlock(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("did not finish after unlock")
	}
	if string(read(t, p)) != "b" {
		t.Fatal("not written")
	}
}

func TestEditFile_LockFileKept(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "f")
	write(t, p, []byte("a"), 0o644)
	lp := filepath.Join(d, "f.lock")
	if err := EditFile(p, EditOptions{LockPath: lp}, func([]byte) ([]byte, error) { return []byte("b"), nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lp); err != nil {
		t.Fatalf("lock file removed: %v", err)
	}
}

func TestParseError(t *testing.T) {
	inner := errors.New("bad")
	e := &ParseError{Path: "/x", Err: inner}
	if e.Error() != "parse /x: bad" || !errors.Is(e, inner) {
		t.Fatal(e.Error())
	}
}

func TestWriteFileAtomic_DanglingSymlink(t *testing.T) {
	for _, rel := range []bool{false, true} {
		d := t.TempDir()
		target := filepath.Join(d, "cfg.json")
		dest := target
		if rel {
			dest = "cfg.json"
		}
		link := filepath.Join(d, "link")
		if err := os.Symlink(dest, link); err != nil {
			t.Fatal(err)
		}
		if err := WriteFileAtomic(link, []byte("new"), 0o600); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("rel=%v link replaced: %v", rel, err)
		}
		if string(read(t, target)) != "new" {
			t.Fatalf("rel=%v target not written", rel)
		}
	}
}

func TestEditFile_CreatesThroughDanglingSymlink(t *testing.T) {
	for _, rel := range []bool{false, true} {
		d := t.TempDir()
		target := filepath.Join(d, "dotfiles", "cfg.json")
		dest := target
		if rel {
			dest = filepath.Join("dotfiles", "cfg.json")
		}
		link := filepath.Join(d, "link")
		if err := os.Symlink(dest, link); err != nil {
			t.Fatal(err)
		}
		err := EditFile(link, EditOptions{CreateIfMissing: []byte("{}")}, func([]byte) ([]byte, error) { return []byte(`{"a":1}`), nil })
		if err != nil {
			t.Fatal(err)
		}
		if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("rel=%v link replaced: %v", rel, err)
		}
		if string(read(t, target)) != `{"a":1}` {
			t.Fatalf("rel=%v target content", rel)
		}
	}
}

func TestWriteFileAtomic_SymlinkLoop(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	_ = os.Symlink(b, a)
	_ = os.Symlink(a, b)
	if err := WriteFileAtomic(a, []byte("x"), 0o600); err == nil {
		t.Fatal("expected error")
	}
}

func TestEditFile_NoopCreateWritesNothing(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "f")
	lock := filepath.Join(d, "f.lock")
	err := EditFile(p, EditOptions{CreateIfMissing: []byte("{}"), LockPath: lock}, func(o []byte) ([]byte, error) { return o, nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{p, lock} {
		if _, err := os.Stat(x); err == nil {
			t.Fatalf("%s created", x)
		}
	}
}
