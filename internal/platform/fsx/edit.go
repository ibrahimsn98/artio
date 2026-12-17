package fsx

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

// ErrConflict means the file changed on disk between reading and writing.
var ErrConflict = errors.New("file changed during edit")

// EditOptions configures EditFile.
type EditOptions struct {
	// LockPath, when non-empty, is flocked (blocking) around the write.
	// The lock file is created if absent and never deleted.
	LockPath string
	// CreateIfMissing, when non-nil, is the "old" content for a missing file.
	CreateIfMissing []byte
	// Perm is the mode of a newly created file; zero means 0o600.
	Perm os.FileMode
}

type snapshot struct {
	data   []byte
	sum    [sha256.Size]byte
	exists bool
}

func readSnapshot(path string) (snapshot, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: caller-supplied config path is the purpose of this package
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return snapshot{}, nil
		}
		return snapshot{}, err
	}
	return snapshot{data: b, sum: sha256.Sum256(b), exists: true}, nil
}

// EditFile reads path, passes its content to edit, and atomically writes the
// result, refusing with ErrConflict if the file changed in the meantime. Any
// error from edit (e.g. *ParseError) leaves the file untouched. A result
// identical to the input is a no-op: no lock, backup or write.
func EditFile(path string, opts EditOptions, edit func(old []byte) ([]byte, error)) error {
	first, err := readSnapshot(path)
	if err != nil {
		return err
	}
	old := first.data
	if !first.exists {
		if opts.CreateIfMissing == nil {
			return fmt.Errorf("edit %s: %w", path, fs.ErrNotExist)
		}
		old = opts.CreateIfMissing
	}
	out, err := edit(bytes.Clone(old))
	if err != nil {
		return err
	}
	if bytes.Equal(out, old) {
		return nil
	}

	if opts.LockPath != "" {
		if err := os.MkdirAll(filepath.Dir(opts.LockPath), 0o755); err != nil { //nolint:gosec // G301: config dirs are conventionally 0755
			return err
		}
		fl := flock.New(opts.LockPath)
		if err := fl.Lock(); err != nil {
			return fmt.Errorf("lock %s: %w", opts.LockPath, err)
		}
		defer func() { _ = fl.Unlock() }()
	}

	second, err := readSnapshot(path)
	if err != nil {
		return err
	}
	if second.exists != first.exists || second.sum != first.sum {
		return fmt.Errorf("edit %s: %w", path, ErrConflict)
	}

	perm := opts.Perm
	if perm == 0 {
		perm = 0o600
	}
	if first.exists {
		if _, err := Backup(path); err != nil {
			return err
		}
	} else {
		target, err := resolve(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // G301: config dirs are conventionally 0755
			return err
		}
	}
	return WriteFileAtomic(path, out, perm)
}
