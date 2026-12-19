package shared_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/remote"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// gitRepo commits files and links (path to target) to a new repository that
// serves partial clones, and returns its URL and commit.
func gitRepo(t *testing.T, files, links map[string]string) (url, sha string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...) //nolint:gosec // G204: test helper, fixed binary
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	writeTree(t, dir, files)
	for p, target := range links {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--quiet")
	git("add", ".")
	git("commit", "--quiet", "-m", "init")
	git("config", "uploadpack.allowFilter", "true")
	git("config", "uploadpack.allowAnySHA1InWant", "true")
	return "file://" + dir, git("rev-parse", "HEAD")
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Plugins behind symlinks are compared with the version Claude Code reads
// for them, as observed with Claude Code 2.1.353. In the marketplace's
// repository it follows every link that stays in it. From another
// repository it keeps only the links inside the plugin's own directory, so
// a plugin.json behind any other link leaves the entry's version.
func TestCheckClaudeFormat_FollowsLinksAsClaudeCode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	const pj = ".claude-plugin/plugin.json"
	mono, _ := gitRepo(t, map[string]string{
		"meta/root.json":      `{"version": "3.1.0"}`,
		"meta/out.json":       `{"version": "3.4.0"}`,
		"packages/in/p.json":  `{"version": "3.3.0"}`,
		"packages/out/README": "its plugin.json leaves the plugin",
	}, map[string]string{
		pj:                   "../meta/root.json",
		"packages/in/" + pj:  "../p.json",
		"packages/out/" + pj: "../../../meta/out.json",
	})
	subdir := func(p string) string {
		return fmt.Sprintf(`{"source": "git-subdir", "url": %q, "path": %q}`, mono, p)
	}
	mkt, _ := gitRepo(t, map[string]string{
		"catalog.json": `{"name": "m", "owner": {"name": "t"}, "plugins": [
			{"name": "folder", "version": "9.9.9", "source": "./plugins/folder"},
			{"name": "parent", "version": "9.9.9", "source": "./linked/folder"},
			{"name": "manifest", "version": "9.9.9", "source": "./plugins/manifest"},
			{"name": "outside", "version": "9.9.9", "source": "./plugins/outside"},
			{"name": "files", "source": "./plugins/files"},
			{"name": "changed", "source": "./plugins/files"},
			{"name": "ext", "version": "9.9.9", "source": {"source": "url", "url": "` + mono + `"}},
			{"name": "in", "version": "9.9.9", "source": ` + subdir("packages/in") + `},
			{"name": "dotted", "version": "9.9.9", "source": ` + subdir("./packages/in/") + `},
			{"name": "out", "version": "9.9.9", "source": ` + subdir("packages/out") + `}
		]}`,
		"packages/folder/" + pj:  `{"version": "1.2.3"}`,
		"packages/files/" + pj:   `{"name": "files"}`,
		"packages/files/hi.md":   "hi",
		"shared/manifest.json":   `{"version": "1.5.0"}`,
		"plugins/manifest/hi.md": "hi",
	}, map[string]string{
		".claude-plugin/marketplace.json": "../catalog.json",
		"linked":                          "packages",
		"plugins/folder":                  "../packages/folder",
		"plugins/files":                   "../packages/files",
		"plugins/manifest/" + pj:          "../../../shared/manifest.json",
		"plugins/outside":                 "../../elsewhere",
	})
	same, changed := t.TempDir(), t.TempDir()
	writeTree(t, same, map[string]string{pj: `{"name": "files"}`, "hi.md": "hi"})
	writeTree(t, changed, map[string]string{pj: `{"name": "files"}`, "hi.md": "hello"})

	tests := []struct {
		name, installed, latest string
		state                   domain.UpdateState
		err                     string
	}{
		{"folder", "1.2.3", "1.2.3", domain.StateUpToDate, ""},
		{"parent", "1.2.0", "1.2.3", domain.StateAvailable, ""},
		{"manifest", "1.5.0", "1.5.0", domain.StateUpToDate, ""},
		{"outside", "9.9.9", "9.9.9", domain.StateUpToDate, ""},
		{"files", "unknown", "unknown", domain.StateUpToDate, ""},
		{"changed", "unknown", "", domain.StateUnknown,
			"installed copy differs from upstream: hi.md; with no version to compare, an update does not replace it: reinstall the plugin"},
		{"ext", "3.1.0", "3.1.0", domain.StateUpToDate, ""},
		{"in", "3.3.0", "3.3.0", domain.StateUpToDate, ""},
		{"dotted", "3.3.0", "3.3.0", domain.StateUpToDate, ""},
		{"out", "9.9.9", "9.9.9", domain.StateUpToDate, ""},
	}
	in := shared.ClaudeFormatInput{
		Tool:         domain.ClaudeCode,
		Marketplaces: []domain.Marketplace{{Name: "m", Source: domain.MarketplaceSource{Type: domain.SourceGit, Value: mkt}}},
		InstallPath: func(id string) string {
			return map[string]string{"files@m": same, "changed@m": changed}[id]
		},
	}
	for _, tc := range tests {
		in.Plugins = append(in.Plugins, domain.Plugin{ID: tc.name + "@m", Name: tc.name, Marketplace: "m", Version: tc.installed})
	}
	client := &remote.Client{Runner: execx.OSRunner{}, Git: "git", CacheDir: t.TempDir()}
	got := map[string]domain.UpdateStatus{}
	for _, st := range shared.CheckClaudeFormat(context.Background(), shared.Options{Remote: client}, in) {
		got[st.Ref] = st
	}
	for _, tc := range tests {
		st := got[tc.name+"@m"]
		if st.State != tc.state || st.Latest != tc.latest || st.Error != tc.err {
			t.Errorf("%s = %+v, want latest %q state %s error %q", tc.name, st, tc.latest, tc.state, tc.err)
		}
	}
}
