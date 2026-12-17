package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

func ptr(b bool) *bool { return &b }

func TestCodex_Marketplaces(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Marketplaces().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(home, "code", "local-mkt")
	want := []domain.Marketplace{
		{Name: "local-mkt", Source: domain.MarketplaceSource{Type: domain.SourceLocal, Value: local}, Location: local, Scope: domain.ScopeUser},
		{
			Name:   "team",
			Source: domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/team/plugins.git", Ref: "main"},
			Scope:  domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// Only source_type "local" has been seen in a real config; other values are
// inferred from the source string, and an unrecognised one keeps its value
// with no type.
func TestCodex_Marketplaces_SourceTypes(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, configFile(home), `[marketplaces.a]
source_type = "git"
source = "owner/a"

[marketplaces.b]
source = "git@example.com:t/b.git"

[marketplaces.c]
source_type = "local"
source = "/srv/c"

[marketplaces.d]
source_type = "builtin"
source = "openai-bundled"
`)
	got, err := a.Marketplaces().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Marketplace{
		{Name: "a", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/a"}, Scope: domain.ScopeUser},
		{Name: "b", Source: domain.MarketplaceSource{Type: domain.SourceGit, Value: "git@example.com:t/b.git"}, Scope: domain.ScopeUser},
		{Name: "c", Source: domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/c"}, Location: "/srv/c", Scope: domain.ScopeUser},
		{Name: "d", Source: domain.MarketplaceSource{Value: "openai-bundled"}, Scope: domain.ScopeUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// setMtime sets p's modification time to base plus offset.
func setMtime(t *testing.T, p string, offset time.Duration) {
	t.Helper()
	tm := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Add(offset)
	if err := os.Chtimes(p, tm, tm); err != nil {
		t.Fatal(err)
	}
}

func TestCodex_Plugins_VersionFromCache(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Plugin{
		{
			ID: "browser@openai-bundled", Name: "browser", Marketplace: "openai-bundled", Version: "26.1212.41730",
			Enabled: ptr(true), Scope: domain.ScopeUser,
		},
		// No cache directory: no version.
		{ID: "lint@local-mkt", Name: "lint", Marketplace: "local-mkt", Enabled: ptr(false), Scope: domain.ScopeUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}

	// With several version directories the newest one wins; files and
	// hidden directories (staging) are not versions.
	base := filepath.Join(home, ".codex", "plugins", "cache", "openai-bundled", "browser")
	for name, offset := range map[string]time.Duration{
		"26.1212.41730": time.Hour, "26.1301.2": 2 * time.Hour, "26.1101.1": 3 * time.Hour,
		".staging": 4 * time.Hour,
	} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o750); err != nil {
			t.Fatal(err)
		}
		setMtime(t, filepath.Join(base, name), offset)
	}
	writeFile(t, filepath.Join(base, "latest.txt"), "x")
	setMtime(t, filepath.Join(base, "latest.txt"), 5*time.Hour)
	got, err = a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Version != "26.1101.1" {
		t.Fatalf("version = %q, want the newest directory 26.1101.1", got[0].Version)
	}
}

// A plugin table without an enabled key has no recorded state, and a
// plugin ID that would leave the cache directory is never looked up there.
func TestCodex_Plugins_NoEnabledKeyAndHostileID(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, filepath.Join(home, ".codex", "plugins", "x", "1.0.0", "f"), "x")
	writeFile(t, filepath.Join(home, ".codex", "plugins", "x", ".codex-remote-plugin-install.json"), "{}")
	writeFile(t, configFile(home), `[plugins."quiet@m"]

[plugins."x@.."]
enabled = true
`)
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Plugin{
		{ID: "quiet@m", Name: "quiet", Marketplace: "m", Scope: domain.ScopeUser},
		{ID: "x@..", Name: "x", Marketplace: "..", Enabled: ptr(true), Scope: domain.ScopeUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// addRemotePlugin puts in the cache a plugin Codex installed from the
// user's ChatGPT account: a version directory and, beside it, the install
// record. It returns the plugin's cache directory.
func addRemotePlugin(t *testing.T, home, mkt, name, version string) string {
	t.Helper()
	base := filepath.Join(home, ".codex", "plugins", "cache", mkt, name)
	writeFile(t, filepath.Join(base, ".codex-remote-plugin-install.json"), `{"schema_version":1,"remote_plugin_id":"plugin_connector_x"}`)
	writeFile(t, filepath.Join(base, version, ".codex-plugin", "plugin.json"), `{"name":"`+name+`","version":"`+version+`"}`)
	return base
}

// Plugins from the user's ChatGPT account are not in config.toml: they are
// the cache's plugin directories with Codex's install record, under any
// marketplace name. They have no enabled state in config.toml. A cached
// plugin without the record is a leftover and is not listed.
func TestCodex_Plugins_RemoteFromCache(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	cache := filepath.Join(home, ".codex", "plugins", "cache")
	addRemotePlugin(t, home, "openai-curated-remote", "gmail", "0.1.10")
	addRemotePlugin(t, home, "workspace-directory", "pages", "1.0.0")
	// The record beside a plugin config.toml lists marks it too.
	writeFile(t, filepath.Join(cache, "openai-bundled", "browser", ".codex-remote-plugin-install.json"), "{}")
	// Not remote: no record, a record that is a directory, hidden
	// directories, and a name that cannot make a plugin ID.
	writeFile(t, filepath.Join(cache, "openai-curated-remote", "stale", "1.0.0", "f"), "x")
	if err := os.MkdirAll(filepath.Join(cache, "m", "odd", ".codex-remote-plugin-install.json"), 0o750); err != nil {
		t.Fatal(err)
	}
	addRemotePlugin(t, home, ".tmp", "x", "1.0.0")
	addRemotePlugin(t, home, "m", ".staging", "1.0.0")
	addRemotePlugin(t, home, "m", "a@b", "1.0.0")
	addRemotePlugin(t, home, "m@n", "x", "1.0.0")

	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Plugin{
		{
			ID: "browser@openai-bundled", Name: "browser", Marketplace: "openai-bundled", Version: "26.1212.41730",
			Enabled: ptr(true), Scope: domain.ScopeUser, Remote: true,
		},
		{ID: "gmail@openai-curated-remote", Name: "gmail", Marketplace: "openai-curated-remote", Version: "0.1.10", Scope: domain.ScopeUser, Remote: true},
		{ID: "lint@local-mkt", Name: "lint", Marketplace: "local-mkt", Enabled: ptr(false), Scope: domain.ScopeUser},
		{ID: "pages@workspace-directory", Name: "pages", Marketplace: "workspace-directory", Version: "1.0.0", Scope: domain.ScopeUser, Remote: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestCodex_Catalog_LocalMarketplace(t *testing.T) {
	a, home, run := newTestAdapter(t)
	writeFile(t, configFile(home), `[marketplaces.local-mkt]
source_type = "local"
source = "`+filepath.Join(home, "code", "local-mkt")+`"

[marketplaces.empty]
source_type = "local"
source = "`+filepath.Join(home, "code", "missing")+`"

[plugins."lint@local-mkt"]
enabled = false
`)
	got, err := a.Plugins().Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// A local marketplace.json carries no version. A local marketplace
	// without one is skipped.
	want := []domain.CatalogEntry{
		{Name: "lint", Marketplace: "local-mkt", Description: "Lints the code.", Category: "development", Installed: true},
		{Name: "fmt", Marketplace: "local-mkt", Description: "Formats the code."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v; a local catalog is read from disk", calls)
	}
}

// pluginListOutput is `codex plugin list --available --json` output for
// marketplace "team", with log lines around the JSON. Items carry keys
// artio does not read, an item of another marketplace, and an item listed
// in both arrays.
const pluginListOutput = `2026-12-17T10:00:00Z  WARN codex_core::config: deprecated key {ignored
{"level": "info", "msg": "loading marketplaces"}
{
  "installed": [
    {"pluginId": "deploy@team", "name": "deploy", "marketplaceName": "team", "version": "2.0.0", "installed": true, "enabled": true,
     "source": {"source": "git", "path": "plugins/deploy"}, "marketplaceSource": {"sourceType": "git", "source": "https://git.example.com/team/plugins.git"},
     "installPolicy": "allowed", "authPolicy": "none", "futureKey": {"x": 1}},
    {"pluginId": "browser@openai-bundled", "name": "browser", "marketplaceName": "openai-bundled", "version": "26.1212.41730", "installed": true, "enabled": true,
     "source": {"source": "bundled", "path": "browser"}, "marketplaceSource": {"sourceType": "bundled", "source": "openai-bundled"},
     "installPolicy": "allowed", "authPolicy": "none"}
  ],
  "available": [
    {"pluginId": "deploy@team", "name": "deploy", "marketplaceName": "team", "version": "2.0.0", "installed": true, "enabled": true,
     "source": {"source": "git", "path": "plugins/deploy"}, "marketplaceSource": {"sourceType": "git", "source": "https://git.example.com/team/plugins.git"},
     "installPolicy": "allowed", "authPolicy": "none"},
    {"pluginId": "review@team", "name": "review", "marketplaceName": "team", "version": "0.3.1", "installed": false, "enabled": false,
     "source": {"source": "git", "path": "plugins/review"}, "marketplaceSource": {"sourceType": "git", "source": "https://git.example.com/team/plugins.git"},
     "installPolicy": "allowed", "authPolicy": "oauth"}
  ]
}
done in 12ms
`

func TestCodex_Catalog_GitViaCLI(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{{Result: execx.Result{Stdout: pluginListOutput, Stderr: "progress\n"}}}
	got, err := a.Plugins().Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.CatalogEntry{
		{Name: "lint", Marketplace: "local-mkt", Description: "Lints the code.", Category: "development", Installed: true},
		{Name: "fmt", Marketplace: "local-mkt", Description: "Formats the code."},
		{Name: "deploy", Marketplace: "team", Version: "2.0.0", Installed: true},
		{Name: "review", Marketplace: "team", Version: "0.3.1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	calls := run.CallLog()
	if len(calls) != 1 {
		t.Fatalf("calls = %+v, want one", calls)
	}
	c := calls[0]
	wantArgs := []string{"plugin", "list", "--available", "--json", "--marketplace=team"}
	if c.Path != a.o.Binary || !slices.Equal(c.Args, wantArgs) || c.Stdin != "" || len(c.Env) != 0 {
		t.Fatalf("call = %+v, want %s %q with no stdin or env", c, a.o.Binary, wantArgs)
	}
}

func TestCodex_Catalog_GitViaCLIFailures(t *testing.T) {
	const cmd = "plugin list --available --json --marketplace=team"
	for _, tt := range []struct {
		name string
		resp execxtest.FakeResponse
	}{
		{"no JSON", execxtest.FakeResponse{Result: execx.Result{Stdout: "Error: no such marketplace\n"}}},
		{"empty", execxtest.FakeResponse{}},
		{"truncated JSON", execxtest.FakeResponse{Result: execx.Result{Stdout: `{"installed": [{"name": "x"`}}},
		{"wrong types", execxtest.FakeResponse{Result: execx.Result{Stdout: `{"installed": {"name": "x"}, "available": []}`}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			run.Responses = []execxtest.FakeResponse{tt.resp}
			got, err := a.Plugins().Catalog(context.Background())
			if err == nil || !strings.Contains(err.Error(), cmd) {
				t.Fatalf("Catalog = %+v, %v; want an error naming %q", got, err, cmd)
			}
		})
	}

	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "boom\n", ExitCode: 2},
		Err:    &execx.ExitError{Cmd: []string{a.o.Binary, "plugin", "list"}, ExitCode: 2, Stderr: "boom\n"},
	}}
	_, err := a.Plugins().Catalog(context.Background())
	var ce *domain.CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 2 || !strings.Contains(ce.Stderr, "boom") {
		t.Fatalf("err = %v, want a CommandError", err)
	}

	o := testOptions(t, copyHome(t), &execxtest.Fake{})
	o.Binary = ""
	b := New(o)
	b.known = nil
	if _, err := b.Plugins().Catalog(context.Background()); !errors.Is(err, domain.ErrBinaryNotFound) {
		t.Fatalf("err = %v, want ErrBinaryNotFound", err)
	}
}

func TestCodex_Skills_SystemReadOnly(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Skills().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(home, ".codex", "skills")
	want := []domain.Skill{
		{
			Name: "s2", Description: "Shared skill installed by the skills CLI.", Path: filepath.Join(skills, "s2"),
			Target: filepath.Join(home, ".agents", "skills", "s2"), Symlink: true, Origin: domain.OriginShared,
			Source: &domain.SkillSource{
				Repo: "owner/skills", URL: "https://github.com/owner/skills.git", Commit: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			},
			Scope: domain.ScopeUser,
		},
		{
			Name: "sys1", Description: "Built-in skill.", Path: filepath.Join(skills, ".system", "sys1"),
			Origin: domain.OriginSystem, ReadOnly: true, Scope: domain.ScopeUser,
		},
		{Name: "u1", Description: "User skill.", Path: filepath.Join(skills, "u1"), Origin: domain.OriginUser, Scope: domain.ScopeUser},
		{
			Name: "b1", Description: "Browser plugin skill.",
			Path:   filepath.Join(home, ".codex", "plugins", "cache", "openai-bundled", "browser", "26.1212.41730", "skills", "b1"),
			Origin: domain.OriginPlugin, PluginID: "browser@openai-bundled", ReadOnly: true, Scope: domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	// A remote plugin's skills are listed like any plugin's.
	writeFile(t, filepath.Join(addRemotePlugin(t, home, "openai-curated-remote", "pages", "0.1.50"), "0.1.50", "skills", "p1", "SKILL.md"),
		"---\nname: p1\ndescription: Pages skill.\n---\nBody.\n")
	got, err = a.Skills().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, domain.Skill{
		Name: "p1", Description: "Pages skill.",
		Path:   filepath.Join(home, ".codex", "plugins", "cache", "openai-curated-remote", "pages", "0.1.50", "skills", "p1"),
		Origin: domain.OriginPlugin, PluginID: "pages@openai-curated-remote", ReadOnly: true, Scope: domain.ScopeUser,
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("with a remote plugin: got\n%+v\nwant\n%+v", got, want)
	}
	d, err := a.Skills().Get(context.Background(), "sys1")
	if err != nil || !d.ReadOnly || d.Origin != domain.OriginSystem || !strings.Contains(d.Body, "Body of sys1.") {
		t.Fatalf("Get = %+v, %v", d, err)
	}
	if _, err := a.Skills().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}
}

func TestCodex_MCP_EnvSubtableAndExtra(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.MCP().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.MCPServer{
		{
			Name: "docs", Transport: domain.TransportHTTP, URL: "https://mcp.example.com/mcp",
			Headers: map[string]string{"X-Api-Key": "fixture-key"}, Enabled: ptr(false),
			Extra: map[string]any{"bearer_token_env_var": "DOCS_TOKEN"}, Scope: domain.ScopeUser,
		},
		{
			Name: "node_repl", Transport: domain.TransportStdio, Command: "node", Args: []string{"/opt/mcp/repl.js"},
			Env:   map[string]string{"REPL_TOKEN": "fixture-token"},
			Extra: map[string]any{"env_vars": []any{"HOME_TOKEN"}, "startup_timeout_sec": int64(30)}, Scope: domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	one, err := a.MCP().Get(context.Background(), "node_repl")
	if err != nil || !reflect.DeepEqual(one, want[1]) {
		t.Fatalf("Get = %+v, %v", one, err)
	}
	if _, err := a.MCP().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}
}

// Every member of env and http_headers lands in the typed maps, so masking
// covers it, even when it is not a string.
func TestCodex_MCP_NonStringEnvValuesStayMaskable(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, configFile(home), `[mcp_servers.x]
command = "x"
args = ["a", 1]

[mcp_servers.x.env]
PORT = 8080
DEBUG = true
`)
	got, err := a.MCP().Get(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Env, map[string]string{"PORT": "8080", "DEBUG": "true"}) {
		t.Fatalf("Env = %+v", got.Env)
	}
	// args that are not all strings are kept as they are.
	if got.Args != nil || !reflect.DeepEqual(got.Extra, map[string]any{"args": []any{"a", int64(1)}}) {
		t.Fatalf("Args = %+v, Extra = %+v", got.Args, got.Extra)
	}
}

func TestCodex_FreshInstall_ListsEmpty(t *testing.T) {
	run := &execxtest.Fake{}
	a := New(testOptions(t, t.TempDir(), run))
	ctx := context.Background()
	if v, err := a.Marketplaces().List(ctx); err != nil || len(v) != 0 {
		t.Errorf("marketplaces = %v, %v", v, err)
	}
	if v, err := a.Plugins().List(ctx); err != nil || len(v) != 0 {
		t.Errorf("plugins = %v, %v", v, err)
	}
	if v, err := a.Plugins().Catalog(ctx); err != nil || len(v) != 0 {
		t.Errorf("catalog = %v, %v", v, err)
	}
	if v, err := a.Skills().List(ctx); err != nil || len(v) != 0 {
		t.Errorf("skills = %v, %v", v, err)
	}
	if v, err := a.MCP().List(ctx); err != nil || len(v) != 0 {
		t.Errorf("mcp = %v, %v", v, err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Errorf("ran %+v", calls)
	}
}

func TestCodex_ConfigWithoutSections(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, configFile(home), "model = \"gpt-5-codex\"\n")
	if v, err := a.MCP().List(context.Background()); err != nil || len(v) != 0 {
		t.Fatalf("mcp = %v, %v", v, err)
	}
	if v, err := a.Plugins().List(context.Background()); err != nil || len(v) != 0 {
		t.Fatalf("plugins = %v, %v", v, err)
	}
}

func TestCodex_MalformedConfigNamesTheFile(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	p := configFile(home)
	writeFile(t, p, "[broken\n")
	ctx := context.Background()
	for name, list := range map[string]func() error{
		"marketplaces": func() error { _, err := a.Marketplaces().List(ctx); return err },
		"plugins":      func() error { _, err := a.Plugins().List(ctx); return err },
		"catalog":      func() error { _, err := a.Plugins().Catalog(ctx); return err },
		"mcp list":     func() error { _, err := a.MCP().List(ctx); return err },
		"mcp get":      func() error { _, err := a.MCP().Get(ctx, "docs"); return err },
	} {
		err := list()
		var pe *fsx.ParseError
		if !errors.As(err, &pe) || pe.Path != p {
			t.Errorf("%s: err = %v, want a ParseError naming %s", name, err, p)
		}
	}
	// Skills do not depend on config.toml; plugin skills are best effort.
	skills, err := a.Skills().List(ctx)
	if err != nil || len(skills) != 3 {
		t.Fatalf("skills = %+v, %v; want s2, sys1 and u1", skills, err)
	}
}

// A value of the wrong type fails only the resource that reads it.
func TestCodex_BadValueFailsOnlyItsResource(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	p := configFile(home)
	writeFile(t, p, `[marketplaces.m]
source_type = "local"
source = "/srv/m"

[plugins."a@m"]
enabled = "yes"
`)
	var pe *fsx.ParseError
	if _, err := a.Plugins().List(context.Background()); !errors.As(err, &pe) || pe.Path != p {
		t.Fatalf("plugins err = %v, want a ParseError naming %s", err, p)
	}
	if m, err := a.Marketplaces().List(context.Background()); err != nil || len(m) != 1 {
		t.Fatalf("marketplaces = %+v, %v", m, err)
	}
	if v, err := a.MCP().List(context.Background()); err != nil || len(v) != 0 {
		t.Fatalf("mcp = %+v, %v", v, err)
	}
}
