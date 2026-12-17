// Package e2e drives the built artio binary against a fixture home that
// merges every tool adapter's testdata/home tree.
package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "regenerate golden files")

const homeToken = "@HOME@"

// fakeCodexVersion is what the fake codex on PATH prints, so the tools golden
// never depends on a codex installed on the host.
const fakeCodexVersion = "codex-cli 0.0.0-e2e"

// toolTrees are the adapter fixture homes merged into the e2e home.
var toolTrees = []string{"claudecode", "codex", "omp", "opencode", "pi"}

var tools = []string{"claude-code", "codex", "omp", "opencode", "pi"}

// resolvedCollisions lists relative paths that two adapter fixtures define
// with different bytes. Each is replaced by a dedicated file under
// testdata/overrides so the merged home is deterministic and every tool's
// fixture still finds the entries it expects.
var resolvedCollisions = map[string]bool{
	".agents/.skill-lock.json":        true,
	".agents/skills/s2/SKILL.md":      true,
	".agents/skills/shared1/SKILL.md": true,
}

var binPath string

func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "artio-e2e-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binPath = filepath.Join(dir, "artio")
	build := exec.Command("go", "build", "-o", binPath, "../../cmd/artio") //nolint:gosec // G204: test builds the binary under test
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build artio: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

type env struct {
	root string // temp root; holds home and fakebin
	home string
}

// newEnv assembles the merged home plus an isolated PATH.
func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvAt(t, t.TempDir())
}

// newEnvAt is newEnv with a caller-chosen root directory.
func newEnvAt(t *testing.T, root string) *env {
	t.Helper()
	e := &env{root: root, home: filepath.Join(root, "home")}
	if err := os.MkdirAll(e.home, 0o750); err != nil { //nolint:gosec // G703: the root is a temp dir or the contributor-chosen demo dir
		t.Fatal(err)
	}
	assembleHome(t, e.home)

	fake := filepath.Join(root, "fakebin")
	if err := os.MkdirAll(fake, 0o750); err != nil { //nolint:gosec // G703: see above
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho '" + fakeCodexVersion + "'\n"
	if err := os.WriteFile(filepath.Join(fake, "codex"), []byte(script), 0o750); err != nil { //nolint:gosec // test fake executable
		t.Fatal(err)
	}
	return e
}

// assembleHome merges each tree into dst, failing on a differing-bytes
// collision unless the path is a declared resolved collision.
func assembleHome(t *testing.T, dst string) {
	t.Helper()
	type seen struct {
		data []byte
		link string
		from string
	}
	got := map[string]seen{}
	collided := map[string]bool{}
	for _, tree := range toolTrees {
		src := filepath.Join("..", "adapter", "tool", tree, "testdata", "home")
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(src, p)
			if err != nil || rel == "." {
				return err
			}
			out := filepath.Join(dst, rel)
			switch {
			case d.IsDir():
				return os.MkdirAll(out, 0o750) //nolint:gosec // G703: see newEnvAt
			case d.Type()&fs.ModeSymlink != 0:
				target, err := os.Readlink(p)
				if err != nil {
					return err
				}
				if prev, ok := got[rel]; ok {
					if prev.link != target {
						t.Fatalf("home collision at %s: symlink %q (%s) vs %q (%s)", rel, prev.link, prev.from, target, tree)
					}
					return nil
				}
				got[rel] = seen{link: target, from: tree}
				return os.Symlink(target, out) //nolint:gosec // G122: fixture copy into t.TempDir()
			default:
				b, err := os.ReadFile(p) //nolint:gosec // fixture path
				if err != nil {
					return err
				}
				b = bytes.ReplaceAll(b, []byte(homeToken), []byte(dst))
				if prev, ok := got[rel]; ok {
					if bytes.Equal(prev.data, b) {
						return nil
					}
					if !resolvedCollisions[rel] {
						t.Fatalf("home collision at %s: %s and %s differ and no override is declared", rel, prev.from, tree)
					}
					collided[rel] = true
					return nil
				}
				got[rel] = seen{data: b, from: tree}
				if resolvedCollisions[rel] {
					return nil // written from overrides below
				}
				return os.WriteFile(out, b, 0o600) //nolint:gosec // destination is under t.TempDir()
			}
		})
		if err != nil {
			t.Fatalf("copy %s: %v", tree, err)
		}
	}
	// A declared collision must really collide; otherwise the list is stale.
	for rel := range resolvedCollisions {
		if !collided[rel] {
			t.Errorf("declared collision %s no longer collides; drop it and its override", rel)
		}
		src := filepath.Join("testdata", "overrides", rel)
		b, err := os.ReadFile(src) //nolint:gosec // fixture path
		if err != nil {
			t.Fatalf("override for %s: %v", rel, err)
		}
		out := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil { //nolint:gosec // G703: see newEnvAt
			t.Fatal(err)
		}
		if err := os.WriteFile(out, b, 0o600); err != nil { //nolint:gosec // under t.TempDir()
			t.Fatal(err)
		}
	}
}

type result struct {
	code           int
	stdout, stderr string
}

// run executes the binary with an explicit, minimal environment.
func (e *env) run(t *testing.T, args ...string) result {
	t.Helper()
	empty := filepath.Join(e.root, "emptybin")
	if err := os.MkdirAll(empty, 0o750); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binPath, append([]string{"--home", e.home}, args...)...) //nolint:gosec // test binary
	cmd.Dir = e.root
	cmd.Env = []string{
		"HOME=" + e.home,
		"PATH=" + empty + string(os.PathListSeparator) + filepath.Join(e.root, "fakebin"),
		"LANG=C",
		"NO_COLOR=1",
	}
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("run %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return result{code: code, stdout: so.String(), stderr: se.String()}
}

// normalize replaces the temp home and temp root (raw and symlink-resolved,
// for macOS /private/var) with the stable tokens $HOME and $ROOT. Fixture
// timestamps are constant, so nothing else varies between runs.
func (e *env) normalize(s string) string {
	for _, h := range uniq(e.home, realPath(e.home)) {
		s = strings.ReplaceAll(s, h, "$HOME")
	}
	for _, r := range uniq(e.root, realPath(e.root)) {
		s = strings.ReplaceAll(s, r, "$ROOT")
	}
	return s
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func uniq(a, b string) []string {
	if a == b {
		return []string{a}
	}
	return []string{a, b}
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil { //nolint:gosec // golden file
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // golden path
	if err != nil {
		t.Fatalf("missing golden %s (run with -update): %v", path, err)
	}
	if string(want) != got {
		t.Errorf("golden %s mismatch\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

// hostLeaks are substrings that must never appear in a golden.
var hostLeaks = []string{"/Applications", "ChatGPT", "/Users/", "/home/", "/private/", "/var/folders", os.Getenv("USER")}

func assertNoHostLeak(t *testing.T, name, s string) {
	t.Helper()
	for _, l := range hostLeaks {
		if l != "" && strings.Contains(s, l) {
			t.Errorf("%s leaks host detail %q:\n%s", name, l, s)
		}
	}
}

func TestE2E_ToolsAndListsGolden(t *testing.T) {
	e := newEnv(t)

	type cmdSpec struct {
		name string
		args []string
	}
	var specs []cmdSpec
	specs = append(specs, cmdSpec{"tools", []string{"tools", "-o", "json"}})
	for _, res := range []string{"plugin", "mcp", "skill"} {
		specs = append(specs, cmdSpec{res + "-all", []string{res, "list", "-o", "json"}})
		for _, tool := range tools {
			specs = append(specs, cmdSpec{res + "-" + tool, []string{res, "list", "-o", "json", "--tool", tool}})
		}
	}

	for _, s := range specs {
		t.Run(s.name, func(t *testing.T) {
			r := e.run(t, s.args...)
			if r.code != 0 && r.code != 4 {
				t.Fatalf("unexpected exit %d\nstderr: %s", r.code, r.stderr)
			}
			if r.code == 4 {
				// A tool without this resource exits 4 (ErrNotSupported); record that, not output.
				checkGolden(t, s.name, fmt.Sprintf("exit %d\n", r.code))
				return
			}
			if !json.Valid([]byte(r.stdout)) {
				t.Fatalf("stdout is not JSON:\n%s", r.stdout)
			}
			got := e.normalize(r.stdout)
			assertNoHostLeak(t, s.name, got)
			if s.name == "tools" && !strings.Contains(got, `"version": "0.0.0-e2e"`) {
				t.Errorf("tools golden lacks the fake codex version:\n%s", got)
			}
			if strings.Contains(s.name, "mcp") {
				for _, secret := range []string{"fixture-key", "fixture-token"} {
					if strings.Contains(got, secret) {
						t.Errorf("%s leaks secret %q", s.name, secret)
					}
				}
			}
			checkGolden(t, s.name, got)
		})
	}
}

func TestE2E_MCPRoundTripOMP(t *testing.T) {
	e := newEnv(t)
	mcp := filepath.Join(e.home, ".omp", "agent", "mcp.json")
	orig, err := os.ReadFile(mcp) //nolint:gosec // under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	// assembleHome writes files as 0600; use a different, distinctive mode so
	// a writer that recreates the file with a default mode is caught.
	wantMode := fs.FileMode(0o640)
	if err := os.Chmod(mcp, 0o640); err != nil { //nolint:gosec // G302: distinctive mode under t.TempDir()
		t.Fatal(err)
	}
	checkMode := func(after string) {
		t.Helper()
		st, err := os.Stat(mcp)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != wantMode {
			t.Errorf("mode after %s = %v, want %v", after, got, wantMode)
		}
	}

	mustRun := func(args ...string) result {
		t.Helper()
		r := e.run(t, args...)
		if r.code != 0 {
			t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", args, r.code, r.stdout, r.stderr)
		}
		return r
	}
	type server struct {
		Name string   `json:"name"`
		Args []string `json:"args"`
	}
	list := func() map[string]server {
		t.Helper()
		r := mustRun("mcp", "list", "-o", "json", "--tool", "omp")
		var rows []server
		if err := json.Unmarshal([]byte(r.stdout), &rows); err != nil {
			t.Fatalf("parse mcp list: %v\n%s", err, r.stdout)
		}
		m := map[string]server{}
		for _, s := range rows {
			m[s.Name] = s
		}
		return m
	}

	mustRun("mcp", "add", "t1", "--command", "echo", "--tool", "omp", "--yes")
	checkMode("add")
	if _, ok := list()["t1"]; !ok {
		t.Fatalf("t1 missing after add: %v", list())
	}
	mustRun("mcp", "edit", "t1", "--arg", "hi", "--tool", "omp", "--yes")
	checkMode("edit")
	if got := list()["t1"].Args; len(got) != 1 || got[0] != "hi" {
		t.Fatalf("t1 args after edit = %q, want [hi]", got)
	}
	mustRun("mcp", "remove", "t1", "--tool", "omp", "--yes")
	checkMode("remove")
	if _, ok := list()["t1"]; ok {
		t.Fatal("t1 still listed after remove")
	}

	final, err := os.ReadFile(mcp) //nolint:gosec // under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(final, orig) {
		t.Errorf("mcp.json not byte-identical after add/edit/remove\n--- original\n%s\n--- final\n%s", orig, final)
	}
	if _, err := os.Stat(mcp + ".artio.bak"); err != nil {
		t.Errorf("backup missing: %v", err)
	}
}
