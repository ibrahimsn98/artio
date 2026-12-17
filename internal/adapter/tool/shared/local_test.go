package shared

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestLocalPluginStatus(t *testing.T) {
	const manifest = ".codex-plugin/plugin.json"
	root := t.TempDir()
	for p, body := range map[string]string{
		"plugins/same/" + manifest:        `{"version": "1.0.0"}`,
		"plugins/newer/" + manifest:       `{"version": " 1.1.0 "}`,
		"plugins/placeholder/" + manifest: `{"version": "0.0.0"}`,
		"plugins/none/" + manifest:        `{"name": "none"}`,
		"plugins/garbled/" + manifest:     `{`,
		"tools/rooted/" + manifest:        `{"version": "2.0.0"}`,
		// A plugin.json the other tool format uses is not read.
		"plugins/otherfmt/.claude-plugin/plugin.json": `{"version": "9.0.0"}`,
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(p)), body)
	}
	if err := os.MkdirAll(filepath.Join(root, "plugins", "isdir", filepath.FromSlash(manifest)), 0o750); err != nil {
		t.Fatal(err)
	}
	local := func(p string) json.RawMessage { return json.RawMessage(`{"source": "local", "path": "` + p + `"}`) }
	m := MarketplaceManifest{PluginRoot: "tools", Plugins: []ManifestPlugin{
		{Name: "same", Source: local("./plugins/same")},
		{Name: "newer", Version: "1.0.0", Source: local("./plugins/newer")},           // the manifest wins
		{Name: "entryonly", Version: " 3.0.0 ", Source: local("./plugins/entryonly")}, // no manifest
		{Name: "placeholder", Version: "1.2.0", Source: local("./plugins/placeholder")},
		{Name: "none", Source: local("./plugins/none")},
		{Name: "otherfmt", Source: local("./plugins/otherfmt")},
		{Name: "garbled", Source: local("./plugins/garbled")},
		{Name: "isdir", Source: local("./plugins/isdir")},
		{Name: "rooted", Source: json.RawMessage(`"rooted"`)}, // a bare name, under pluginRoot
		{Name: "escape", Source: local("./plugins/../../outside")},
		{Name: "remote", Source: json.RawMessage(`{"source": "github", "repo": "owner/remote"}`)},
	}}
	const noVersion = "neither .codex-plugin/plugin.json nor the marketplace entry declares a version"
	cases := []struct {
		name, current, latest string
		state                 domain.UpdateState
		err                   string
	}{
		{"same", "1.0.0", "1.0.0", domain.StateUpToDate, ""},
		{"newer", "1.0.0", "1.1.0", domain.StateAvailable, ""},
		{"entryonly", "1.0.0", "3.0.0", domain.StateAvailable, ""},
		{"placeholder", "1.2.0", "1.2.0", domain.StateUpToDate, ""},
		{"none", "1.0.0", "", domain.StateUnknown, noVersion},
		{"otherfmt", "1.0.0", "", domain.StateUnknown, noVersion},
		{"garbled", "1.0.0", "", domain.StateUnknown,
			"read plugins/garbled/.codex-plugin/plugin.json in the marketplace: unexpected end of JSON input"},
		{"isdir", "1.0.0", "", domain.StateUnknown,
			"read plugins/isdir/.codex-plugin/plugin.json in the marketplace: is a directory"},
		{"rooted", "2.0.0", "2.0.0", domain.StateUpToDate, ""},
		{"escape", "1.0.0", "", domain.StateUnknown, `marketplace entry path "./plugins/../../outside" contains ".."`},
		{"remote", "1.0.0", "", domain.StateUnknown, "the marketplace entry's source is not a path inside the marketplace"},
		{"gone", "1.0.0", "", domain.StateUnknown, `not listed in marketplace "local"`},
		// Not in the tool's cache: nothing to compare with.
		{"same", "", "1.0.0", domain.StateUnknown, "the installed version is unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name+"@"+tc.current, func(t *testing.T) {
			p := domain.Plugin{ID: tc.name + "@local", Name: tc.name, Marketplace: "local", Version: tc.current}
			got := LocalPluginStatus(domain.Codex, p, root, m, manifest)
			want := domain.UpdateStatus{
				Tool: domain.Codex, Kind: domain.KindPlugin, Ref: p.ID,
				Current: tc.current, Latest: tc.latest, State: tc.state, Error: tc.err,
			}
			if got != want {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

// A plugin kept in a local marketplace (a relative entry) is compared with
// the version Claude Code computes for it in the marketplace's folder:
// plugin.json, then the entry's. With neither, Claude Code records
// "unknown" and its update copies the plugin again from the folder, so the
// installed copy is compared with it file by file. Nothing goes upstream.
func TestCheckClaudeFormat_LocalMarketplacePlugins(t *testing.T) {
	const pj = ".claude-plugin/plugin.json"
	root, other, cache := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(dir string, files map[string]string) {
		t.Helper()
		for p, body := range files {
			writeFile(t, filepath.Join(dir, filepath.FromSlash(p)), body)
		}
	}
	write(root, map[string]string{
		manifestRel: `{"name": "loc", "metadata": {"pluginRoot": "./tools"}, "plugins": [
		  {"name": "same", "source": "./plugins/same"},
		  {"name": "newer", "source": "./plugins/newer"},
		  {"name": "entry", "version": "2.1.0", "source": "./plugins/entry"},
		  {"name": "rooted", "source": "rooted"},
		  {"name": "unchanged", "source": "./plugins/unchanged"},
		  {"name": "edited", "source": "./plugins/edited"},
		  {"name": "reformatted", "source": "./plugins/reformatted"},
		  {"name": "nocopy", "source": "./plugins/nocopy"},
		  {"name": "gonecopy", "source": "./plugins/gonecopy"},
		  {"name": "dropped", "source": "./plugins/dropped"},
		  {"name": "linked", "source": "./plugins/linked"},
		  {"name": "escape", "source": "./plugins/../../outside"},
		  {"name": "abs", "source": {"source": "directory", "path": "/opt/abs"}}
		]}`,
		"plugins/same/" + pj:                  `{"version": "1.0.0"}`,
		"plugins/newer/" + pj:                 `{"version": "1.1.0"}`,
		"plugins/entry/" + pj:                 `{"name": "entry"}`,
		"tools/rooted/" + pj:                  `{"version": "3.0.0"}`,
		"plugins/unchanged/commands/hello.md": "Say hello.\n",
		"plugins/edited/commands/hello.md":    "Say hello again.\n",
		"plugins/edited/hooks.json":           `{"hooks": {"Stop": []}}`,
		"plugins/dropped/" + pj:               `{"name": "dropped"}`,
		"plugins/edited/README.md":            "Same.\n",
		"plugins/reformatted/" + pj:           `{"name":"reformatted"}`,
		"plugins/nocopy/commands/hello.md":    "Say hello.\n",
		"plugins/gonecopy/commands/hello.md":  "Say hello.\n",
	})
	// A file source: its plugins resolve from two levels up, as Claude Code
	// resolves them.
	write(other, map[string]string{
		manifestRel:             `{"name": "file", "plugins": [{"name": "viafile", "source": "./plugins/viafile"}]}`,
		"plugins/viafile/" + pj: `{"version": "1.0.0"}`,
	})
	write(cache, map[string]string{
		"unchanged/commands/hello.md": "Say hello.\n",
		"edited/commands/hello.md":    "Say hello.\n",
		"edited/README.md":            "Same.\n",
		"edited/old.md":               "Removed from the folder.\n",
		"reformatted/" + pj:           "{\n  \"name\": \"reformatted\"\n}\n",
		"edited/hooks.json":           `{"hooks": {}}`,
		"same/" + pj:                  `{"version": "1.0.0"}`,
		"same/commands/extra.md":      "Not in the folder.\n",
		"dropped/" + pj:               `{"name": "dropped", "version": "1.0.0"}`,
		"linked/commands/hello.md":    "Say hello.\n",
	})
	writeFile(t, filepath.Join(root, "plugins", "linked", "commands", "hello.md"), "Say hello.\n")
	if err := os.Symlink("hello.md", filepath.Join(root, "plugins", "linked", "commands", "link.md")); err != nil {
		t.Fatal(err)
	}
	installs := map[string]string{
		"same@loc":        filepath.Join(cache, "same"), // a different copy: the version decides
		"dropped@loc":     filepath.Join(cache, "dropped"),
		"linked@loc":      filepath.Join(cache, "linked"),
		"unchanged@loc":   filepath.Join(cache, "unchanged"),
		"edited@loc":      filepath.Join(cache, "edited"),
		"reformatted@loc": filepath.Join(cache, "reformatted"),
		"gonecopy@loc":    filepath.Join(cache, "gonecopy"),
	}
	rem := &fakeRemote{}
	in := ClaudeFormatInput{
		Tool: domain.ClaudeCode,
		Marketplaces: []domain.Marketplace{
			{Name: "loc", Source: domain.MarketplaceSource{Type: domain.SourceLocal, Value: root}},
			{Name: "file", Source: domain.MarketplaceSource{Type: domain.SourceLocal, Value: filepath.Join(other, manifestRel)}},
		},
		Plugins: []domain.Plugin{
			plugin("same@loc", "1.0.0", ""),
			plugin("newer@loc", "1.0.0", ""),
			plugin("entry@loc", "2.0.0", ""), // plugin.json declares none: the entry's
			plugin("rooted@loc", "3.0.0", ""),
			plugin("unchanged@loc", "unknown", ""),
			plugin("edited@loc", "unknown", ""),
			plugin("reformatted@loc", "unknown", ""), // the same JSON data
			plugin("nocopy@loc", "unknown", ""),      // no installed copy known
			plugin("gonecopy@loc", "unknown", ""),
			plugin("dropped@loc", "1.0.0", ""), // installed when it declared one
			plugin("linked@loc", "unknown", ""),
			plugin("escape@loc", "1.0.0", ""),
			plugin("abs@loc", "1.0.0", ""), // not kept in the marketplace's folder
			plugin("viafile@file", "0.9.0", ""),
		},
		InstallPath: func(id string) string { return installs[id] },
	}
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))

	check := func(ref, cur, latest string, state domain.UpdateState, errMsg string) {
		t.Helper()
		st := got["plugin:"+ref]
		if st.Current != cur || st.Latest != latest || st.State != state || st.Error != errMsg {
			t.Errorf("%s = %+v, want current %q latest %q state %s error %q", ref, st, cur, latest, state, errMsg)
		}
	}
	check("same@loc", "1.0.0", "1.0.0", domain.StateUpToDate, "")
	check("newer@loc", "1.0.0", "1.1.0", domain.StateAvailable, "")
	check("entry@loc", "2.0.0", "2.1.0", domain.StateAvailable, "")
	check("rooted@loc", "3.0.0", "3.0.0", domain.StateUpToDate, "")
	check("unchanged@loc", "unknown", "unknown", domain.StateUpToDate, "")
	check("edited@loc", "unknown", "unknown", domain.StateAvailable,
		"installed copy differs from the plugin's folder in the marketplace: commands/hello.md, hooks.json, old.md")
	check("dropped@loc", "1.0.0", "unknown", domain.StateAvailable,
		"installed copy differs from the plugin's folder in the marketplace: .claude-plugin/plugin.json")
	check("linked@loc", "unknown", "", domain.StateUnknown,
		"read the plugin's folder in the marketplace: commands/link.md is not a regular file")
	check("reformatted@loc", "unknown", "unknown", domain.StateUpToDate, "")
	check("nocopy@loc", "unknown", "", domain.StateUnknown,
		"neither .claude-plugin/plugin.json nor the marketplace entry declares a version")
	check("escape@loc", "1.0.0", "", domain.StateUnknown, `marketplace entry path "./plugins/../../outside" contains ".."`)
	check("abs@loc", "1.0.0", "", domain.StateUnknown, "the marketplace lists no version, and no installed commit is recorded")
	check("viafile@file", "0.9.0", "1.0.0", domain.StateAvailable, "")
	if st := got["plugin:gonecopy@loc"]; st.State != domain.StateUnknown || !strings.HasPrefix(st.Error, "read the installed copy: ") {
		t.Errorf("gonecopy@loc = %+v, want unknown, reading the installed copy failed", st)
	}
	if calls := rem.callLog(); len(calls) != 0 {
		t.Fatalf("remote calls = %v, want none", calls)
	}
}
