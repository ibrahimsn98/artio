package shared

import (
	"encoding/json"
	"os"
	"path/filepath"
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
