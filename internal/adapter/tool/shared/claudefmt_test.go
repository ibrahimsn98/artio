package shared

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "claude", name)) //nolint:gosec // G304: test fixture
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestParseInstalledPlugins_V2(t *testing.T) {
	got, err := ParseInstalledPlugins(fixture(t, "installed_plugins_v2.json"), "/p/installed_plugins.json")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]InstalledEntry{
		"superpowers@claude-plugins-official": {{
			Scope:        "user",
			InstallPath:  "/home/u/.claude/plugins/cache/claude-plugins-official/superpowers/7.0.2",
			Version:      "7.0.2",
			GitCommitSha: "22f0b463e7a5e579904dd6211a520321035526f7",
			InstalledAt:  mustTime(t, "2026-01-28T13:53:12.774Z"),
			LastUpdated:  mustTime(t, "2026-12-15T19:14:23.983Z"),
		}},
		"context7@claude-plugins-official": {
			{
				Scope:        "project",
				InstallPath:  "/home/u/.claude/plugins/cache/claude-plugins-official/context7/unknown",
				Version:      "unknown",
				GitCommitSha: "03ee161f621d00000000c6d084b4dfcb99a12be0",
				InstalledAt:  mustTime(t, "2026-01-28T13:54:11.075Z"),
				// "not a time" gives a zero time rather than failing the file.
			},
			{
				Scope:        "user",
				InstallPath:  "/home/u/.claude/plugins/cache/claude-plugins-official/context7/unknown",
				Version:      "unknown",
				GitCommitSha: "03ee161f621d00000000c6d084b4dfcb99a12be0",
				InstalledAt:  mustTime(t, "2026-01-28T13:54:11.075Z"),
				LastUpdated:  mustTime(t, "2026-12-16T19:59:51.977Z"),
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseInstalledPlugins_UnknownVersion(t *testing.T) {
	const path = "/p/installed_plugins.json"
	cases := map[string][]byte{
		"version 1":         fixture(t, "installed_plugins_v1.json"),
		"version 3":         []byte(`{"version": 3, "plugins": {}}`),
		"no version":        []byte(`{"plugins": {}}`),
		"string version":    []byte(`{"version": "2", "plugins": {}}`),
		"invalid json":      []byte(`{"version": 2,`),
		"plugin not a list": []byte(`{"version": 2, "plugins": {"a@b": {"scope": "user"}}}`),
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseInstalledPlugins(b, path)
			var pe *fsx.ParseError
			if !errors.As(err, &pe) || pe.Path != path {
				t.Fatalf("err = %v, want *fsx.ParseError naming %s", err, path)
			}
			if !strings.Contains(err.Error(), "installed_plugins.json") {
				t.Fatalf("error %q does not name the file", err)
			}
		})
	}
}

func TestParseMarketplaceManifest(t *testing.T) {
	m, err := ParseMarketplaceManifest(fixture(t, "marketplace.json"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "m1" || len(m.Plugins) != 3 {
		t.Fatalf("manifest = %+v", m)
	}
	p := m.Plugins[0]
	if p.Name != "local-plugin" || p.Description != "Lives in the marketplace repo." || p.Version != "1.2.0" ||
		p.Category != "development" || string(p.Source) != `"./plugins/local-plugin"` {
		t.Fatalf("plugin 0 = %+v (source %s)", p, p.Source)
	}
	if m.Plugins[2].Version != "" {
		t.Fatalf("null version = %q, want empty", m.Plugins[2].Version)
	}
	if _, err := ParseMarketplaceManifest([]byte(`{"name":`)); err == nil {
		t.Fatal("want an error for invalid JSON")
	}
}

// metadata.pluginRoot is the directory a marketplace's bare plugin source
// names resolve under.
func TestParseMarketplaceManifest_PluginRoot(t *testing.T) {
	for in, want := range map[string]string{
		`{"name": "m", "metadata": {"pluginRoot": " ./plugins "}, "plugins": []}`: "./plugins",
		`{"name": "m", "metadata": {}, "plugins": []}`:                            "",
		`{"name": "m", "plugins": []}`:                                            "",
	} {
		m, err := ParseMarketplaceManifest([]byte(in))
		if err != nil || m.PluginRoot != want {
			t.Errorf("%s: pluginRoot %q, %v; want %q", in, m.PluginRoot, err, want)
		}
	}
}

func TestClaudeSource(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want domain.MarketplaceSource
	}{
		{"github", `{"source":"github","repo":"owner/repo"}`, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"}},
		{"github ref", `{"source":"github","repo":"owner/repo","ref":"v2"}`, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: "v2"}},
		{"url", `{"source":"url","url":"https://example.com/marketplace.json"}`, domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/marketplace.json"}},
		{"git", `{"source":"git","url":"git@example.com:o/r.git","ref":"main"}`, domain.MarketplaceSource{Type: domain.SourceGit, Value: "git@example.com:o/r.git", Ref: "main"}},
		{"git-subdir", `{"source":"git-subdir","url":"https://example.com/mono.git","path":"plugins/x"}`, domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://example.com/mono.git"}},
		{"directory", `{"source":"directory","path":"/srv/marketplace"}`, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/marketplace"}},
		{"local", `{"source":"local","path":"/srv/marketplace"}`, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/marketplace"}},
		{"file", `{"source":"file","path":"/srv/marketplace.json"}`, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/marketplace.json"}},
		{"relative path string", `"./plugins/foo"`, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "./plugins/foo"}},
		{"npm", `{"source":"npm","package":"@scope/x"}`, domain.MarketplaceSource{}},
		{"unknown type", `{"source":"carrier-pigeon"}`, domain.MarketplaceSource{}},
		{"malformed", `{"source":`, domain.MarketplaceSource{}},
		{"empty", ``, domain.MarketplaceSource{}},
		{"null", `null`, domain.MarketplaceSource{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClaudeSource(json.RawMessage(tc.raw)); got != tc.want {
				t.Fatalf("ClaudeSource(%s) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestSourceArg(t *testing.T) {
	cases := []struct {
		src  domain.MarketplaceSource
		want string
	}{
		{domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: "main"}, "owner/repo"},
		{domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://example.com/r.git"}, "https://example.com/r.git"},
		{domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/m.json"}, "https://example.com/m.json"},
		{domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/m"}, "/srv/m"},
		{domain.MarketplaceSource{Type: "other", Value: "x"}, ""},
	}
	for _, tc := range cases {
		if got := SourceArg(tc.src); got != tc.want {
			t.Errorf("SourceArg(%+v) = %q, want %q", tc.src, got, tc.want)
		}
	}
}

func TestSplitPluginID(t *testing.T) {
	cases := []struct{ id, name, mkt string }{
		{"a@b", "a", "b"},
		{"@scope/x@mkt", "@scope/x", "mkt"},
		{"x@y@z", "x@y", "z"},
		{"plain", "plain", ""},
		{"@scope/x", "@scope/x", ""},
		{"a@", "a", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		name, mkt := SplitPluginID(tc.id)
		if name != tc.name || mkt != tc.mkt {
			t.Errorf("SplitPluginID(%q) = (%q, %q), want (%q, %q)", tc.id, name, mkt, tc.name, tc.mkt)
		}
	}
}
