// Package fsx provides safe file primitives for editing tool config files:
// atomic writes that preserve mode and symlinks, backups, and guarded edits.
package fsx

import (
	"fmt"
	"os"
	"path/filepath"
)

// BackupSuffix is appended to a path to name its backup file.
const BackupSuffix = ".artio.bak"

// ParseError reports that a file's content could not be parsed. Edit
// functions return it so nothing is written.
type ParseError struct {
	Path string
	Err  error
}

// Error implements error.
func (e *ParseError) Error() string { return fmt.Sprintf("parse %s: %v", e.Path, e.Err) }

// Unwrap returns the underlying parse error.
func (e *ParseError) Unwrap() error { return e.Err }

// maxSymlinkHops bounds manual symlink following.
const maxSymlinkHops = 40

// resolve follows symlinks, including dangling ones. If the final target does
// not exist yet, its parent directory is resolved instead (when that exists).
func resolve(path string) (string, error) {
	p, err := filepath.EvalSymlinks(path)
	if err == nil {
		return p, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	cur := path
	for hops := 0; ; hops++ {
		if hops > maxSymlinkHops {
			return "", fmt.Errorf("resolve %s: too many symlinks", path)
		}
		st, lerr := os.Lstat(cur)
		if lerr != nil || st.Mode()&os.ModeSymlink == 0 {
			break
		}
		dest, rerr := os.Readlink(cur)
		if rerr != nil {
			return "", rerr
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(cur), dest)
		}
		cur = dest
	}
	dir, derr := filepath.EvalSymlinks(filepath.Dir(cur))
	if derr != nil {
		if os.IsNotExist(derr) {
			return filepath.Clean(cur), nil
		}
		return "", derr
	}
	return filepath.Join(dir, filepath.Base(cur)), nil
}

// WriteFileAtomic writes data to path via a temp file and rename. Symlinks
// are followed (the link stays a link). An existing file keeps its mode; a
// new file gets perm.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	target, err := resolve(path)
	if err != nil {
		return err
	}
	mode := perm
	if st, err := os.Stat(target); err == nil {
		mode = st.Mode().Perm()
	}
	return writeResolved(target, data, mode)
}

// writeResolved atomically writes to an already-resolved path with an exact mode.
func writeResolved(target string, data []byte, mode os.FileMode) (err error) {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".artio-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Chmod(mode); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmpName, target); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// syncDir is a best-effort fsync of a directory.
func syncDir(dir string) {
	d, err := os.Open(dir) //nolint:gosec // G304: directory derived from a caller-supplied config path
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// Backup copies path to path+".artio.bak" (overwriting), keeping the source
// file's mode. The backup sits beside path as given, holding the resolved
// target's bytes. A missing source returns "", nil.
func Backup(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	st, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(target) //nolint:gosec // G304: caller-supplied config path is the purpose of this package
	if err != nil {
		return "", err
	}
	bak := path + BackupSuffix
	bakTarget, err := resolve(bak)
	if err != nil {
		return "", err
	}
	if err := writeResolved(bakTarget, data, st.Mode().Perm()); err != nil {
		return "", err
	}
	return bak, nil
}
