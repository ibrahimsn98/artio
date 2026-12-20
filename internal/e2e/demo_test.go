package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/store/jsonfile"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// nowToken stands for the time the demo home is made, so that its update
// report counts as fresh and artio does not check again when the UI opens.
const nowToken = "@NOW@"

// TestDemoHome is a contributor helper, not a test. With ARTIO_DEMO_HOME=<dir>
// it assembles the demo home and fakebin under <dir>, so the web UI can be
// served (and screenshotted) without reading any real tool configuration.
// Run it through `make demo-home DIR=<abs dir>`.
func TestDemoHome(t *testing.T) {
	dir := os.Getenv("ARTIO_DEMO_HOME")
	if dir == "" {
		t.Skip("set ARTIO_DEMO_HOME=<dir> to assemble a demo home")
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("ARTIO_DEMO_HOME must be an absolute path, got %q", dir)
	}
	e := newDemoEnv(t, dir)
	t.Logf("demo home ready: %s", e.home)
}

// TestDemo_IsRealistic keeps the demo loading, and as demanding as a real
// setup: one very long description once pushed the skills table's actions off
// the page, and the small e2e fixtures could not show it.
func TestDemo_IsRealistic(t *testing.T) {
	e := newDemoEnv(t, t.TempDir())
	list := func(args ...string) []map[string]any {
		t.Helper()
		r := e.run(t, append(args, "-o", "json")...)
		if r.code != 0 {
			t.Fatalf("%v: exit %d: %s", args, r.code, r.stderr)
		}
		var items []map[string]any
		if err := json.Unmarshal([]byte(r.stdout), &items); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, r.stdout)
		}
		return items
	}

	for _, tool := range list("tools") {
		if tool["detected"] != true {
			t.Errorf("%v is not detected", tool["id"])
		}
	}

	skills := list("skill", "list", "--tool", "claude-code")
	longest, origins := 0, map[any]bool{}
	for _, s := range skills {
		d, _ := s["description"].(string)
		longest = max(longest, len(d))
		origins[s["origin"]] = true
	}
	if len(skills) < 30 || longest < 900 {
		t.Errorf("%d Claude Code skills, longest description %d; want at least 30 and 900", len(skills), longest)
	}
	for _, origin := range []string{"user", "plugin", "shared"} {
		if !origins[origin] {
			t.Errorf("no Claude Code skill of origin %q", origin)
		}
	}

	// An unreadable report counts as none, so the demo would lose it silently.
	report, err := jsonfile.NewUpdateCache(filepath.Join(e.home, ".cache", "artio", "updates.json")).Load(t.Context())
	if err != nil || report.Stale(time.Now(), time.Hour) {
		t.Fatalf("update report checked at %v, err %v; want a fresh one", report.CheckedAt, err)
	}
	// Like a real report, it covers every tool and names only what is installed.
	nameField := map[domain.ResourceKind]string{
		domain.KindMarketplace: "name", domain.KindPlugin: "id", domain.KindSkill: "name",
	}
	for _, tool := range tools {
		refs := map[domain.ResourceKind][]string{}
		for _, it := range report.For(domain.ToolID(tool)).Items {
			refs[it.Kind] = append(refs[it.Kind], it.Ref)
		}
		if len(refs) == 0 {
			t.Errorf("no update status for %s", tool)
		}
		for kind, want := range refs {
			installed := map[any]bool{}
			for _, have := range list(string(kind), "list", "--tool", tool) {
				installed[have[nameField[kind]]] = true
			}
			for _, ref := range want {
				if !installed[ref] {
					t.Errorf("the report has %s %s of %s, which is not installed", kind, ref, tool)
				}
			}
		}
	}
}

// newDemoEnv is newEnv under root, with sample data in place of the merged
// fixtures.
func newDemoEnv(t *testing.T, root string) *env {
	t.Helper()
	e := &env{root: root, home: filepath.Join(root, "home")}
	copyDemoFiles(t, e.home)
	writeDemoSkills(t, e.home)
	writeFakeCodex(t, root)
	return e
}

func copyDemoFiles(t *testing.T, dst string) {
	t.Helper()
	tokens := strings.NewReplacer(homeToken, dst, nowToken, time.Now().UTC().Format(time.RFC3339))
	src := filepath.Join("testdata", "demo", "home")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // fixture path
		if err != nil {
			return err
		}
		return writeDemoFile(filepath.Join(dst, rel), []byte(tokens.Replace(string(b))))
	})
	if err != nil {
		t.Fatalf("copy the demo home: %v", err)
	}
}

// writeDemoSkills makes a SKILL.md for every entry of skills.json, and the
// links through which several tools share one.
func writeDemoSkills(t *testing.T, home string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "demo", "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	var skills []struct {
		Dir, Name, Description string
		LinkedFrom             []string
	}
	if err := json.Unmarshal(b, &skills); err != nil {
		t.Fatal(err)
	}
	for _, s := range skills {
		var md bytes.Buffer
		// %q quotes as YAML does for the plain text used here.
		fmt.Fprintf(&md, "---\nname: %s\ndescription: %q\n---\n\n# %s\n\n%s\n", s.Name, s.Description, s.Name, demoSkillBody)
		if err := writeDemoFile(filepath.Join(home, s.Dir, "SKILL.md"), md.Bytes()); err != nil {
			t.Fatal(err)
		}
		for _, from := range s.LinkedFrom {
			dir := filepath.Join(home, from)
			target, err := filepath.Rel(dir, filepath.Join(home, s.Dir))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // G703: see writeFakeCodex
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(dir, s.Name)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func writeDemoFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil { //nolint:gosec // G703: see writeFakeCodex
		return err
	}
	return os.WriteFile(path, b, 0o600) //nolint:gosec // G703: see writeFakeCodex
}

const demoSkillBody = "## Steps\n\n" +
	"1. Read what is there before changing anything.\n" +
	"2. Make the smallest change that solves the problem.\n" +
	"3. Check the result, and say what you checked.\n\n" +
	"## Example\n\n```sh\nmake test\n```\n\n" +
	"| When | Do |\n|---|---|\n| Something is unclear | Ask |\n| A check fails | Stop and explain |\n"
