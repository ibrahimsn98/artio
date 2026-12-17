package shared

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// emptyBlobID is the object id git gives an empty file.
const emptyBlobID = "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391"

func TestInstalledFiles(t *testing.T) {
	root := t.TempDir()
	for p, body := range map[string]string{
		"README.md":                  "hi\n",
		"empty":                      "",
		".claude-plugin/plugin.json": `{"name":"x"}`,
		"skills/.in_use/9":           "a plugin file, not Claude Code's marker",
		".in_use/32191":              "Claude Code's marker",
		".orphaned_at":               "1765000000000",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(p)), body)
	}
	got, err := installedFiles(root, 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"README.md":                  gitBlobID([]byte("hi\n")),
		"empty":                      emptyBlobID,
		".claude-plugin/plugin.json": gitBlobID([]byte(`{"name":"x"}`)),
		"skills/.in_use/9":           gitBlobID([]byte("a plugin file, not Claude Code's marker")),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestInstalledFiles_Refuses(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, root string) string // returns the path to scan
		errPart string
	}{
		{"symlink inside", func(t *testing.T, root string) string {
			writeFile(t, filepath.Join(root, "a.txt"), "a")
			if err := os.Symlink("a.txt", filepath.Join(root, "link.txt")); err != nil {
				t.Fatal(err)
			}
			return root
		}, "link.txt"},
		{"root is a symlink", func(t *testing.T, root string) string {
			writeFile(t, filepath.Join(root, "real", "a.txt"), "a")
			if err := os.Symlink("real", filepath.Join(root, "copy")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(root, "copy")
		}, "not a directory"},
		{"root is a file", func(t *testing.T, root string) string {
			writeFile(t, filepath.Join(root, "a.txt"), "a")
			return filepath.Join(root, "a.txt")
		}, "not a directory"},
		{"too many files", func(t *testing.T, root string) string {
			for _, n := range []string{"a", "b", "c", "d"} {
				writeFile(t, filepath.Join(root, n), n)
			}
			return root
		}, "more than 3 files"},
		{"too many bytes", func(t *testing.T, root string) string {
			writeFile(t, filepath.Join(root, "a"), "12345")
			writeFile(t, filepath.Join(root, "b"), "123456")
			return root
		}, "more than 10 bytes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := installedFiles(tc.setup(t, t.TempDir()), 3, 10)
			if err == nil || !strings.Contains(err.Error(), tc.errPart) {
				t.Fatalf("got %v, %v; want an error containing %q", got, err, tc.errPart)
			}
		})
	}
	if _, err := installedFiles(filepath.Join(t.TempDir(), "gone"), 3, 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing root: got %v, want fs.ErrNotExist", err)
	}
}
