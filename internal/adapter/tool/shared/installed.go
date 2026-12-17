package shared

import (
	"crypto/sha1" //nolint:gosec // G505: git object ids are SHA-1, not a security check
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Claude Code's own entries at the top of an installed plugin copy, which
// are not the plugin's files.
const (
	inUseDir   = ".in_use"      // a marker per process using the copy
	orphanedAt = ".orphaned_at" // when the copy stopped being installed
)

// pluginFiles lists the files of a plugin's directory at root (an installed
// copy, or its folder in a local marketplace), by slash-separated path, with
// their git object ids, leaving out Claude Code's markers at the top. It refuses, with an error, a root that is not a
// directory, an entry that is not a regular file (a symlink is not
// followed), and a copy over maxFiles files or maxBytes bytes.
func pluginFiles(root string, maxFiles int, maxBytes int64) (map[string]string, error) {
	files := map[string]string{}
	var total int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case rel == ".":
			if !d.IsDir() {
				return fmt.Errorf("%s is not a directory", root)
			}
			return nil
		case rel == inUseDir && d.IsDir():
			return fs.SkipDir
		case rel == orphanedAt && d.Type().IsRegular(), d.IsDir():
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is not a regular file", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if len(files) == maxFiles {
			return fmt.Errorf("more than %d files", maxFiles)
		}
		if total += info.Size(); total > maxBytes {
			return fmt.Errorf("more than %d bytes", maxBytes)
		}
		data, err := os.ReadFile(p) //nolint:gosec // G304: a plugin copy the tool installed
		if err != nil {
			return err
		}
		files[rel] = blobObjectID(data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// blobObjectID is the object id git gives a file holding data.
func blobObjectID(data []byte) string {
	h := sha1.New() //nolint:gosec // G401: git object ids are SHA-1
	h.Write([]byte("blob " + strconv.Itoa(len(data)) + "\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
