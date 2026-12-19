package remote_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/remote"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

// linksRepo is localRepo plus plugins reached through symlinks, the way
// marketplaces share folders between plugins, and links that lead nowhere a
// repository can answer for.
func linksRepo(t *testing.T) (url, sha string) {
	t.Helper()
	url, _ = localRepo(t)
	src := strings.TrimPrefix(url, "file://")
	for p, body := range map[string]string{
		"packages/a/.claude-plugin/plugin.json": `{"version":"1.0.0"}`,
		"packages/a/commands/hi.md":             "hi",
		"shared/m.json":                         `{"version":"2.0.0"}`,
		"plugins/plain/plugin.json":             `{"version":"3.0.0"}`,
		"sub/in/real.json":                      `{"version":"4.0.0"}`,
		"sub/in2/m.json":                        `{"version":"5.0.0"}`,
	} {
		writeFile(t, filepath.Join(src, p), body)
	}
	if err := os.Chmod(filepath.Join(src, "shared/m.json"), 0o700); err != nil { //nolint:gosec // G302: an executable file is a regular one too
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "m.json")
	writeFile(t, outside, `{"version":"6.0.0"}`)
	links := map[string]string{
		"plugins/a":             "../packages/a",       // a plugin's folder
		"plugins/chain":         "../shared/a",         // a link to a link
		"shared/a":              "../packages/a/",      //
		"linked":                "packages",            // a folder above the plugin's
		"plugins/manifest.json": "../shared/m.json",    // the file itself
		"plugins/root":          "..",                  // the whole repository
		"plugins/folder.json":   "../packages/a",       // a folder, asked for as a file
		"plugins/none":          "../packages/none",    // nothing there
		"plugins/self":          "self",                // a loop
		"plugins/ping":          "pong",                // a longer loop
		"plugins/pong":          "ping",                //
		"plugins/abs.json":      outside,               // out of the repository
		"plugins/up.json":       "../../shared/m.json", //
		"plugins/slash.json":    "/../shared/m.json",   // absolute, though it resolves by name
		"packages/a/inner.md":   "commands/hi.md",      // inside a listed folder
		"hops/0":                "../shared/m.json",    //
		"sub/in/plugin.json":    "real.json",           // stays in sub/in
		"sub/in/out.json":       "../../shared/m.json", // leaves sub/in
		"sub/in/near.json":      "../in2/m.json",       // leaves it for a folder named alike
		"sub/link":              "in",                  //
	}
	for i := 1; i <= 10; i++ { // hops/N goes through N+1 links
		links[fmt.Sprintf("hops/%d", i)] = fmt.Sprint(i - 1)
	}
	for p, target := range links {
		p = filepath.Join(src, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, src, "add", ".")
	// Targets no file system would take, as a hostile repository can hold.
	for p, target := range map[string]string{
		"plugins/long.json": strings.Repeat("./", 2100) + "../shared/m.json",
		"plugins/nul.json":  "../shared/m.json\x00",
		"plugins/empty":     "",
	} {
		f := filepath.Join(t.TempDir(), "target")
		writeFile(t, f, target)
		runGit(t, src, "update-index", "--add", "--cacheinfo", "120000,"+runGit(t, src, "hash-object", "-w", f)+","+p)
	}
	runGit(t, src, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--quiet", "-m", "links")
	runGit(t, src, "config", "uploadpack.allowFilter", "true")
	runGit(t, src, "config", "uploadpack.allowAnySHA1InWant", "true")
	return url, runGit(t, src, "rev-parse", "HEAD")
}

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A symlink is followed as in a checkout, whichever part of the path it is,
// and the file comes back under the path asked for. One that leads out of
// the repository, to no file, or through too many links is left out, and
// never fails the files read with it.
func TestFetchFiles_FollowsLinks(t *testing.T) {
	url, sha := linksRepo(t)
	want := map[string]string{
		"plugins/plain/plugin.json":                         `{"version":"3.0.0"}`,
		"plugins/a/.claude-plugin/plugin.json":              `{"version":"1.0.0"}`,
		"plugins/chain/.claude-plugin/plugin.json":          `{"version":"1.0.0"}`,
		"linked/a/.claude-plugin/plugin.json":               `{"version":"1.0.0"}`,
		"plugins/manifest.json":                             `{"version":"2.0.0"}`,
		"plugins/root/shared/m.json":                        `{"version":"2.0.0"}`,
		"plugins/root/plugins/a/.claude-plugin/plugin.json": `{"version":"1.0.0"}`,
		"hops/9": `{"version":"2.0.0"}`, // ten links
	}
	paths := []string{
		"plugins/folder.json", "plugins/root", "plugins/none/plugin.json", "plugins/self", "plugins/self/x.json",
		"plugins/ping/x.json", "plugins/abs.json", "plugins/up.json", "plugins/long.json", "plugins/nul.json",
		"plugins/empty/plain/plugin.json", "plugins/slash.json", "hops/10", "missing/plugin.json",
	}
	for p := range want {
		paths = append(paths, p)
	}
	got, gotSHA, err := osClient(t).FetchFiles(context.Background(), url, "", paths)
	if err != nil {
		t.Fatal(err)
	}
	if gotSHA != sha {
		t.Errorf("read at %s, want %s", gotSHA, sha)
	}
	for p, body := range want {
		if string(got[p]) != body {
			t.Errorf("%s = %q, want %q", p, got[p], body)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s was read as %q, want it left out", p, got[p])
		}
	}
}

// Following links costs git processes only when there is one to follow.
func TestFetchFiles_NoLinkCostsNothing(t *testing.T) {
	url, _ := linksRepo(t)
	run := &recordingRunner{}
	c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir()}
	if _, _, err := c.FetchFiles(context.Background(), url, "", []string{"plugins/plain/plugin.json", "plugins/plain/none.json"}); err != nil {
		t.Fatal(err)
	}
	if lists, reads := gitRuns(run, "ls-tree"), contentReads(run.cmds); lists != 1 || reads != 1 {
		t.Errorf("listed trees %d times and read content %d times, want once each", lists, reads)
	}
}

// gitRuns counts the recorded git commands that ran sub.
func gitRuns(r *recordingRunner, sub string) int {
	n := 0
	for _, c := range r.cmds {
		if hasArgs(c.Args, sub) {
			n++
		}
	}
	return n
}

// A folder reached through a symlink is listed as a checkout shows it: the
// target's files, under the path asked for. Links inside a folder are
// listed, not followed.
func TestListTree_FollowsLinksToFolders(t *testing.T) {
	url, sha := linksRepo(t)
	src := strings.TrimPrefix(url, "file://")
	id := func(p string) string { return runGit(t, src, "rev-parse", sha+":"+p) }
	manifest, hi := id("packages/a/.claude-plugin/plugin.json"), id("packages/a/commands/hi.md")
	got, err := osClient(t).ListTree(context.Background(), url, sha, []string{
		"plugins/a", "linked/a", "plugins/plain", "plugins/none", "plugins/self", "plugins/manifest.json", "missing",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"plugins/a":                            "", // the links themselves
		"plugins/none":                         "",
		"plugins/self":                         "",
		"plugins/manifest.json":                "",
		"plugins/a/.claude-plugin/plugin.json": manifest,
		"plugins/a/commands/hi.md":             hi,
		"plugins/a/inner.md":                   "",
		"linked/a/.claude-plugin/plugin.json":  manifest,
		"linked/a/commands/hi.md":              hi,
		"linked/a/inner.md":                    "",
		"plugins/plain/plugin.json":            id("plugins/plain/plugin.json"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}

	// A link to the repository's root lists all of it.
	got, err = osClient(t).ListTree(context.Background(), url, sha, []string{"plugins/root"})
	if err != nil {
		t.Fatal(err)
	}
	if got["plugins/root/packages/a/commands/hi.md"] != hi || got["plugins/root/plugins/plain/plugin.json"] == "" {
		t.Errorf("plugins/root does not list the repository: %v", got)
	}
}

// Listing folders that are there takes one listing.
func TestListTree_NoLinkCostsNothing(t *testing.T) {
	url, sha := linksRepo(t)
	run := &recordingRunner{}
	c := &remote.Client{Runner: run, Git: "git", CacheDir: t.TempDir()}
	if _, err := c.ListTree(context.Background(), url, sha, []string{".", "packages/a", "packages", "plugins/plain"}); err != nil {
		t.Fatal(err)
	}
	if lists, reads := gitRuns(run, "ls-tree"), contentReads(run.cmds); lists != 1 || reads != 0 {
		t.Errorf("listed trees %d times and read content %d times, want once and never", lists, reads)
	}
}

// FetchFile follows links only while they stay in root, the directory a
// plugin is taken from: Claude Code drops the others when it installs one,
// and refuses a root that is itself behind a link.
func TestFetchFile_LinksStayInRoot(t *testing.T) {
	url, sha := linksRepo(t)
	for _, tc := range []struct{ root, path, want string }{
		{"sub/in", "sub/in/real.json", `{"version":"4.0.0"}`},
		{"sub/in", "sub/in/plugin.json", `{"version":"4.0.0"}`},
		{"sub/in", "sub/in/out.json", ""},
		{"sub/in", "sub/in/near.json", ""},
		{"sub/link", "sub/link/real.json", ""},
		{".", "sub/in/out.json", `{"version":"2.0.0"}`},
		{".", "sub/link/plugin.json", `{"version":"4.0.0"}`},
	} {
		got, gotSHA, err := osClient(t).FetchFile(context.Background(), url, "", tc.root, tc.path)
		if string(got) != tc.want || gotSHA != sha || (tc.want == "") != errors.Is(err, domain.ErrNotFound) || (tc.want != "" && err != nil) {
			t.Errorf("%s in %s: got %q at %q, %v; want %q at %s", tc.path, tc.root, got, gotSHA, err, tc.want, sha)
		}
	}
}

func TestFetchFile_BadRoot(t *testing.T) {
	for _, root := range []string{"", "..", "/etc", "-x", "./sub", "sub/", "a//b"} {
		_, _, err := fakeClient(&execxtest.Fake{}).FetchFile(context.Background(), "https://github.com/a/b.git", "", root, "sub/x.json")
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("root %q: got %v", root, err)
		}
	}
}
