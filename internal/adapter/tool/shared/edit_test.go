package shared

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
	"github.com/ibrahimsn98/artio/internal/platform/tomledit"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: test helper
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func assertNoBackup(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p + fsx.BackupSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup %s exists (err=%v), want nothing written", p+fsx.BackupSuffix, err)
	}
}

func TestEditFile_ConflictMapsToDomain(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	writeFile(t, p, `{"a":1}`)
	err := EditFile(p, fsx.EditOptions{}, func([]byte) ([]byte, error) {
		// Another writer changes the file while the edit is in flight.
		writeFile(t, p, `{"a":2}`)
		return []byte(`{"a":3}`), nil
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("err = %v, want domain.ErrConflict", err)
	}
	if !errors.Is(err, fsx.ErrConflict) {
		t.Fatalf("err = %v, want fsx.ErrConflict too", err)
	}
	if got := readFile(t, p); got != `{"a":2}` {
		t.Fatalf("file = %q, want the concurrent writer's content", got)
	}
}

func TestEditFile_OtherErrorsPassThrough(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.json")
	writeFile(t, p, `{}`)
	sentinel := errors.New("boom")
	err := EditFile(p, fsx.EditOptions{}, func([]byte) ([]byte, error) { return nil, sentinel })
	if !errors.Is(err, sentinel) || errors.Is(err, domain.ErrConflict) {
		t.Fatalf("err = %v, want the edit error unchanged", err)
	}
}

func TestEditJSON_ParseErrorWritesNothing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "broken.json")
	const broken = `{"mcpServers": {`
	writeFile(t, p, broken)
	called := false
	err := EditJSON(p, fsx.EditOptions{}, func(*jsonedit.Doc) error {
		called = true
		return nil
	})
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || pe.Path != p {
		t.Fatalf("err = %v, want *fsx.ParseError for %s", err, p)
	}
	if called {
		t.Fatal("fn called on a document that failed to parse")
	}
	if got := readFile(t, p); got != broken {
		t.Fatalf("file changed: %q", got)
	}
	assertNoBackup(t, p)
}

func TestEditJSON_KeepsComments(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mcp.json")
	writeFile(t, p, "{\n  // servers I use\n  \"mcpServers\": {}\n}\n")
	err := EditJSON(p, fsx.EditOptions{}, func(d *jsonedit.Doc) error {
		return d.Set(jsonedit.Pointer("mcpServers", "a/b"), map[string]any{"command": "x"})
	})
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if !strings.Contains(got, "// servers I use") {
		t.Fatalf("comment lost:\n%s", got)
	}
	d, err := jsonedit.Parse([]byte(got))
	if err != nil {
		t.Fatal(err)
	}
	var cmd string
	if ok, err := d.Get(jsonedit.Pointer("mcpServers", "a/b", "command"), &cmd); err != nil || !ok || cmd != "x" {
		t.Fatalf("command = %q (ok=%v, err=%v)", cmd, ok, err)
	}
	if _, err := os.Stat(p + fsx.BackupSuffix); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
}

func TestEditJSON_CreatesMissingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "opencode.json")
	opts := fsx.EditOptions{CreateIfMissing: []byte("{}\n")}
	err := EditJSON(p, opts, func(d *jsonedit.Doc) error {
		return d.Set(jsonedit.Pointer("mcp", "m"), map[string]any{"type": "local"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, p); !strings.Contains(got, `"mcp"`) {
		t.Fatalf("file = %q", got)
	}
}

func TestEditTOML_SetKeyKeepsComment(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	writeFile(t, p, "# my plugins\n[plugins.\"a@b\"]\nenabled = true # keep me\n")
	err := EditTOML(p, fsx.EditOptions{}, func(d *tomledit.Doc) error {
		return d.SetKey([]string{"plugins", "a@b"}, "enabled", false)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "# my plugins\n[plugins.\"a@b\"]\nenabled = false # keep me\n"
	if got := readFile(t, p); got != want {
		t.Fatalf("file =\n%s\nwant\n%s", got, want)
	}
}

func TestEditTOML_ParseErrorWritesNothing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	const broken = "[plugins\nenabled = true\n"
	writeFile(t, p, broken)
	err := EditTOML(p, fsx.EditOptions{}, func(*tomledit.Doc) error { return nil })
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || pe.Path != p {
		t.Fatalf("err = %v, want *fsx.ParseError for %s", err, p)
	}
	if got := readFile(t, p); got != broken {
		t.Fatalf("file changed: %q", got)
	}
	assertNoBackup(t, p)
}

// TestEditParsed_InvalidOutputWritesNothing pins the defense-in-depth
// re-parse: output the parser rejects is never written.
func TestEditParsed_InvalidOutputWritesNothing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.cfg")
	writeFile(t, p, "good")
	parse := func(b []byte) (string, error) {
		if string(b) != "good" {
			return "", errors.New("not good")
		}
		return string(b), nil
	}
	render := func(string) ([]byte, error) { return []byte("bad"), nil }
	err := editParsed(p, fsx.EditOptions{}, parse, render, func(string) error { return nil })
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || pe.Path != p {
		t.Fatalf("err = %v, want *fsx.ParseError for %s", err, p)
	}
	if got := readFile(t, p); got != "good" {
		t.Fatalf("file changed: %q", got)
	}
	assertNoBackup(t, p)
}
