package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

func listPlugins(t *testing.T, a *Adapter) []domain.Plugin {
	t.Helper()
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func listMCP(t *testing.T, a *Adapter) []domain.MCPServer {
	t.Helper()
	got, err := a.MCP().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The V1 fixture is opencode.jsonc, with comments: its "plugin" array holds
// an unpinned and a pinned npm spec, and plugins/local.ts is a local plugin.
func TestOpenCode_ReadsJSONC(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV1)
	want := []domain.Plugin{
		{ID: "@scope/bar@1.2.0", Name: "@scope/bar", Version: "1.2.0", Scope: domain.ScopeUser},
		{
			ID: "local.ts", Name: "local.ts", Source: filepath.Join(configDir(home), "plugins", "local.ts"),
			Scope: domain.ScopeUser, ReadOnly: true,
		},
		{ID: "opencode-foo", Name: "opencode-foo", Scope: domain.ScopeUser},
	}
	if got := listPlugins(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins\ngot  %+v\nwant %+v", got, want)
	}
	servers := listMCP(t, a)
	if len(servers) != 2 || servers[0].Name != "docs" || servers[1].Name != "fs" {
		t.Fatalf("mcp = %+v", servers)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v; reads are file reads", calls)
	}
}

// A local server's command array splits into Command and Args, environment
// is Env, and cwd is kept in Extra; a remote server has url and headers,
// with oauth and timeout in Extra. V1 "enabled" is Enabled.
func TestOpenCode_MCPLocalCommandSplit(t *testing.T) {
	a, _, _ := newTestAdapter(t, homeV1)
	want := []domain.MCPServer{
		{
			Name: "docs", Transport: domain.TransportHTTP, URL: "https://mcp.example.com/mcp",
			Headers: map[string]string{"Authorization": "Bearer fixture-token"},
			Enabled: ptr(false),
			Extra:   map[string]any{"oauth": false, "timeout": float64(10000)},
			// Declared even when false: masking leaves a boolean alone.
			SecretExtra: []string{"oauth"},
			Scope:       domain.ScopeUser,
		},
		{
			Name: "fs", Transport: domain.TransportStdio, Command: "npx",
			Args:    []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"},
			Env:     map[string]string{"API_KEY": "fixture-key"},
			Enabled: ptr(true),
			Extra:   map[string]any{"cwd": "/srv"},
			Scope:   domain.ScopeUser,
		},
	}
	if got := listMCP(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	got, err := a.MCP().Get(context.Background(), "fs")
	if err != nil || !reflect.DeepEqual(got, want[1]) {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := a.MCP().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// The V2 fixture: "plugins" holds an unpinned string, a pinned string, a
// {package, options} object, a local path and a filter entry; servers live
// in mcp.servers with "disabled", and a timeout object goes to Extra.
func TestOpenCode_V2Read(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV2)
	cfg := configDir(home)
	wantPlugins := []domain.Plugin{
		{ID: "./plugins/local", Name: "./plugins/local", Source: "./plugins/local", Scope: domain.ScopeUser, ReadOnly: true},
		{ID: "@acme/opencode-plugin@1.0.0", Name: "@acme/opencode-plugin", Version: "1.0.0", Scope: domain.ScopeUser},
		{ID: "legacy.js", Name: "legacy.js", Source: filepath.Join(cfg, "plugin", "legacy.js"), Scope: domain.ScopeUser, ReadOnly: true},
		{ID: "opencode-acme-plugin", Name: "opencode-acme-plugin", Scope: domain.ScopeUser},
		{ID: "opencode-wakatime@2.0.1", Name: "opencode-wakatime", Version: "2.0.1", Scope: domain.ScopeUser},
		{ID: "pkgdir", Name: "pkgdir", Source: filepath.Join(cfg, "plugins", "pkgdir"), Scope: domain.ScopeUser, ReadOnly: true},
	}
	if got := listPlugins(t, a); !reflect.DeepEqual(got, wantPlugins) {
		t.Fatalf("plugins\ngot  %+v\nwant %+v", got, wantPlugins)
	}
	wantMCP := []domain.MCPServer{
		{
			Name: "playwright", Transport: domain.TransportStdio, Command: "npx", Args: []string{"@playwright/mcp"},
			Env:     map[string]string{"PW_TOKEN": "fixture-pw"},
			Enabled: ptr(true),
			Extra:   map[string]any{"timeout": map[string]any{"catalog": float64(30000), "execution": float64(30000)}},
			Scope:   domain.ScopeUser,
		},
		{
			Name: "search", Transport: domain.TransportHTTP, URL: "https://search.example.com/mcp",
			Headers: map[string]string{"X-Api-Key": "fixture-search"},
			Enabled: ptr(false),
			Extra: map[string]any{"oauth": map[string]any{ //nolint:gosec // G101: a synthetic fixture secret
				"clientId": "fixture-oc-client", "clientSecret": "fixture-oc-oauth",
			}},
			SecretExtra: []string{"oauth"},
			Scope:       domain.ScopeUser,
		},
	}
	if got := listMCP(t, a); !reflect.DeepEqual(got, wantMCP) {
		t.Fatalf("mcp\ngot  %+v\nwant %+v", got, wantMCP)
	}
}

func TestOpenCode_ShapeDetection(t *testing.T) {
	for _, tt := range []struct {
		name   string
		doc    string
		want   shape
		marked bool
	}{
		// No shape markers (no plugin or plugins key, and no mcp or an
		// empty one): read as V1; an edit picks the shape by version.
		{"empty", `{}`, shapeV1, false},
		{"schema only", `{"$schema": "https://opencode.ai/config.json"}`, shapeV1, false},
		{"other keys only", `{"theme": "dark", "model": "x/y", "share": "manual"}`, shapeV1, false},
		{"empty mcp", `{"mcp": {}}`, shapeV1, false},
		{"null mcp", `{"mcp": null}`, shapeV1, false},
		{"comments only", "{\n  // nothing yet\n}", shapeV1, false},
		{"v1 plugin", `{"plugin": ["a"]}`, shapeV1, true},
		{"v1 empty plugin", `{"plugin": []}`, shapeV1, true},
		{"v1 flat mcp", `{"mcp": {"fs": {"type": "local", "command": ["x"]}}}`, shapeV1, true},
		{"v1 plugin beside an empty mcp", `{"plugin": [], "mcp": {}}`, shapeV1, true},
		{"v2 plugins", `{"plugins": []}`, shapeV2, true},
		{"v2 plugins null", `{"plugins": null}`, shapeV2, true},
		{"v2 plugins beside a v1 server", `{"plugins": [], "mcp": {"fs": {"type": "local"}}}`, shapeV2, true},
		{"v2 plugins beside an empty mcp", `{"plugins": [], "mcp": {}}`, shapeV2, true},
		{"v2 servers", `{"mcp": {"servers": {"pw": {"type": "local", "command": ["x"]}}}}`, shapeV2, true},
		{"v2 empty servers", `{"mcp": {"servers": {}}}`, shapeV2, true},
		// In V1 a server may be called "servers"; it then has a string type.
		{"v1 server named servers", `{"mcp": {"servers": {"type": "local", "command": ["x"]}}}`, shapeV1, true},
		{"v1 remote server named servers", `{"mcp": {"servers": {"type": "remote", "url": "https://x"}}}`, shapeV1, true},
		// A V2 server may be called "type"; its value is an object.
		{"v2 server named type", `{"mcp": {"servers": {"type": {"type": "local"}}}}`, shapeV2, true},
		{"servers not an object", `{"mcp": {"servers": "x"}}`, shapeV1, true},
		{"servers null", `{"mcp": {"servers": null}}`, shapeV1, true},
		{"mcp not an object", `{"mcp": []}`, shapeV1, true},
		{"jsonc", "{\n  // comment\n  \"mcp\": {\"servers\": {},},\n}", shapeV2, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, err := jsonedit.Parse([]byte(tt.doc))
			if err != nil {
				t.Fatal(err)
			}
			got, marked, err := detectShape(d)
			if err != nil || got != tt.want || marked != tt.marked {
				t.Fatalf("detectShape = %v, %v, %v; want %v, %v", got, marked, err, tt.want, tt.marked)
			}
		})
	}
	d, err := jsonedit.Parse([]byte(`["not", "an", "object"]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := detectShape(d); err == nil {
		t.Fatal("detectShape of an array: want an error")
	}
}

// In V1, a server called "servers" is listed as a server, not read as the
// V2 servers object.
func TestOpenCode_V1ServerNamedServers(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	writeFile(t, v1File(home), `{"mcp": {"servers": {"type": "local", "command": ["srv", "--stdio"]}}}`)
	got := listMCP(t, a)
	if len(got) != 1 || got[0].Name != "servers" || got[0].Command != "srv" || got[0].Transport != domain.TransportStdio {
		t.Fatalf("mcp = %+v", got)
	}
}

// V1 local plugins may be ["path", {options}] tuples: read-only, with the
// path as ID. Elements that name no plugin are skipped.
func TestOpenCode_V1TupleEntryReadOnly(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	if err := os.RemoveAll(filepath.Join(configDir(home), "plugins")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, v1File(home), `{"plugin": [
  ["./plugin/local.ts", {"flag": true}],
  "opencode-foo@0.3.1",
  "file:///srv/plugins/x.ts",
  "../shared/y.js",
  "/abs/z.ts",
  42,
  [],
  ""
]}`)
	want := []domain.Plugin{
		{ID: "../shared/y.js", Name: "../shared/y.js", Source: "../shared/y.js", Scope: domain.ScopeUser, ReadOnly: true},
		{ID: "./plugin/local.ts", Name: "./plugin/local.ts", Source: "./plugin/local.ts", Scope: domain.ScopeUser, ReadOnly: true},
		{ID: "/abs/z.ts", Name: "/abs/z.ts", Source: "/abs/z.ts", Scope: domain.ScopeUser, ReadOnly: true},
		{ID: "file:///srv/plugins/x.ts", Name: "file:///srv/plugins/x.ts", Source: "file:///srv/plugins/x.ts", Scope: domain.ScopeUser, ReadOnly: true},
		{ID: "opencode-foo@0.3.1", Name: "opencode-foo", Version: "0.3.1", Scope: domain.ScopeUser},
	}
	if got := listPlugins(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// Filter entries ("-name", "*") are not plugins; a V2 object whose package
// is a local path is read-only.
func TestOpenCode_V2FilterAndLocalObjectEntries(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV2)
	writeFile(t, v2File(home), `{"plugins": ["*", "-opencode-x", {"package": "./plugins/dev", "options": {}}, {"options": {}}, "opencode-y"]}`)
	var ids []string
	for _, p := range listPlugins(t, a) {
		if p.Source == "" || p.Source == "./plugins/dev" {
			ids = append(ids, p.ID)
		}
	}
	if want := []string{"./plugins/dev", "opencode-y"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %q, want %q", ids, want)
	}
}

func TestSplitSpec(t *testing.T) {
	for _, tt := range []struct{ in, name, version string }{
		{"opencode-foo", "opencode-foo", ""},
		{"opencode-foo@1.2.0", "opencode-foo", "1.2.0"},
		{"@scope/bar", "@scope/bar", ""},
		{"@scope/bar@1.2.0", "@scope/bar", "1.2.0"},
		{"@scope/bar@^1.2.0", "@scope/bar", "^1.2.0"},
		{"opencode-foo@latest", "opencode-foo", "latest"},
		// Not npm specs: no version is split off.
		{"github:owner/repo", "github:owner/repo", ""},
		{"git+ssh://git@github.com/o/r.git", "git+ssh://git@github.com/o/r.git", ""},
	} {
		if name, v := splitSpec(tt.in); name != tt.name || v != tt.version {
			t.Errorf("splitSpec(%q) = %q, %q; want %q, %q", tt.in, name, v, tt.name, tt.version)
		}
	}
}

// Local plugins are .js and .ts files and plugin package directories in
// plugins/ and plugin/; plugins/ wins a name both have.
func TestOpenCode_LocalPluginFiles(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	writeFile(t, v1File(home), `{}`)
	cfg := configDir(home)
	writeFile(t, filepath.Join(cfg, "plugin", "local.ts"), "// shadowed by plugins/local.ts\n")
	writeFile(t, filepath.Join(cfg, "plugin", "old.js"), "")
	writeFile(t, filepath.Join(cfg, "plugin", "notes.md"), "")
	writeFile(t, filepath.Join(cfg, "plugins", ".hidden.ts"), "")
	writeFile(t, filepath.Join(cfg, "plugins", "pkg", "package.json"), "{}")
	writeFile(t, filepath.Join(cfg, "plugins", "idx", "index.ts"), "")
	writeFile(t, filepath.Join(cfg, "plugins", "empty", "README.md"), "")
	writeFile(t, filepath.Join(cfg, "plugins", "node_modules", "dep", "package.json"), "{}")
	writeFile(t, filepath.Join(cfg, "plugins", "package.json"), "{}")
	var got []string
	for _, p := range listPlugins(t, a) {
		if !p.ReadOnly {
			t.Errorf("%s is not read-only", p.ID)
		}
		got = append(got, p.ID+" "+p.Source)
	}
	want := []string{
		"idx " + filepath.Join(cfg, "plugins", "idx"),
		"local.ts " + filepath.Join(cfg, "plugins", "local.ts"),
		"old.js " + filepath.Join(cfg, "plugin", "old.js"),
		"pkg " + filepath.Join(cfg, "plugins", "pkg"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

// Skills come from skills/ and skill/ (skills/ wins a name both have). A
// skill linked from ~/.agents/skills is a shared-installer skill; the
// directories of other tools are not listed.
func TestOpenCode_Skills(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	cfg := configDir(home)
	writeFile(t, filepath.Join(cfg, "skill", "k1", "SKILL.md"), "---\ndescription: shadowed\n---\n")
	writeFile(t, filepath.Join(home, ".claude", "skills", "c1", "SKILL.md"), "---\ndescription: claude\n---\n")
	got, err := a.Skills().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		name, desc, path string
		origin           domain.SkillOrigin
	}
	var rows []row
	for _, s := range got {
		rows = append(rows, row{s.Name, s.Description, s.Path, s.Origin})
	}
	want := []row{
		{"k1", "Skill in the plural skills directory.", filepath.Join(cfg, "skills", "k1"), domain.OriginUser},
		{"k2", "Skill in the singular skill directory.", filepath.Join(cfg, "skill", "k2"), domain.OriginUser},
		{"shared1", "Shared skill installed by the skills CLI.", filepath.Join(cfg, "skills", "shared1"), domain.OriginShared},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", rows, want)
	}
	s := got[2]
	if !s.Symlink || s.Target != filepath.Join(home, ".agents", "skills", "shared1") ||
		s.Source == nil || s.Source.URL != "https://github.com/owner/skills.git" || s.Source.Commit != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("shared1 = %+v (source %+v)", s, s.Source)
	}

	d, err := a.Skills().Get(context.Background(), "k2")
	if err != nil || d.Body != "\nBody of k2.\n" || d.Frontmatter["name"] != "k2" {
		t.Fatalf("Get = %+v, %v", d, err)
	}
	if _, err := a.Skills().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// A fresh install has no config file and no directories: every list is
// empty, with no error.
func TestOpenCode_MissingConfig(t *testing.T) {
	a := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	ctx := context.Background()
	if p, err := a.Plugins().List(ctx); err != nil || len(p) != 0 {
		t.Fatalf("plugins = %+v, %v", p, err)
	}
	if m, err := a.MCP().List(ctx); err != nil || len(m) != 0 {
		t.Fatalf("mcp = %+v, %v", m, err)
	}
	if s, err := a.Skills().List(ctx); err != nil || len(s) != 0 {
		t.Fatalf("skills = %+v, %v", s, err)
	}
}

// A config file with no shape markers lists no config plugins and no
// servers, and reading it does not ask opencode for its version.
func TestOpenCode_ConfigFileWithoutKeys(t *testing.T) {
	for _, doc := range []string{
		`{"$schema": "https://opencode.ai/config.json"}`,
		`{"$schema": "https://opencode.ai/config.json", "mcp": {}}`,
		`{}`,
	} {
		a, home, run := newTestAdapter(t, homeV2)
		writeFile(t, v2File(home), doc)
		if m := listMCP(t, a); len(m) != 0 {
			t.Fatalf("%s: mcp = %+v", doc, m)
		}
		for _, p := range listPlugins(t, a) {
			if !p.ReadOnly {
				t.Fatalf("%s: plugin %+v did not come from a local file", doc, p)
			}
		}
		if _, err := a.MCP().Get(context.Background(), "fs"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: get err = %v, want ErrNotFound", doc, err)
		}
		if calls := run.CallLog(); len(calls) != 0 {
			t.Fatalf("%s: reads ran %+v", doc, calls)
		}
	}
}

// opencode.jsonc is read when it exists, even beside opencode.json (which
// file OpenCode prefers is not documented); otherwise opencode.json.
func TestOpenCode_ConfigFilePrecedence(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	writeFile(t, v2File(home), `{"mcp": {"from-json": {"type": "remote", "url": "https://json"}}}`)
	if m := listMCP(t, a); len(m) != 2 || m[0].Name != "docs" {
		t.Fatalf("mcp = %+v, want the servers of opencode.jsonc", m)
	}
	if err := os.Remove(v1File(home)); err != nil {
		t.Fatal(err)
	}
	if m := listMCP(t, a); len(m) != 1 || m[0].Name != "from-json" {
		t.Fatalf("mcp = %+v, want the servers of opencode.json", m)
	}
}

// A config file that does not parse fails plugins and MCP with an error
// naming it; skills still list.
func TestOpenCode_MalformedConfig(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	writeFile(t, v1File(home), `{ "plugin": [ broken`)
	var pe *fsx.ParseError
	if _, err := a.Plugins().List(context.Background()); !errors.As(err, &pe) || pe.Path != v1File(home) {
		t.Fatalf("plugins err = %v, want a ParseError naming the file", err)
	}
	if _, err := a.MCP().List(context.Background()); !errors.As(err, &pe) || pe.Path != v1File(home) {
		t.Fatalf("mcp err = %v, want a ParseError naming the file", err)
	}
	if s, err := a.Skills().List(context.Background()); err != nil || len(s) == 0 {
		t.Fatalf("skills = %+v, %v", s, err)
	}
}

// A section of the wrong type fails that resource alone.
func TestOpenCode_WrongTypes(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	writeFile(t, v1File(home), `{"plugin": "opencode-foo", "mcp": {"fs": {"type": "local", "command": ["x"]}}}`)
	var pe *fsx.ParseError
	if _, err := a.Plugins().List(context.Background()); !errors.As(err, &pe) || pe.Path != v1File(home) {
		t.Fatalf("plugins err = %v, want a ParseError naming the file", err)
	}
	if m := listMCP(t, a); len(m) != 1 {
		t.Fatalf("mcp = %+v", m)
	}

	writeFile(t, v1File(home), `{"plugin": ["opencode-foo"], "mcp": {"fs": "x"}}`)
	if _, err := a.MCP().List(context.Background()); !errors.As(err, &pe) {
		t.Fatalf("mcp err = %v, want a ParseError", err)
	}
	if p := listPlugins(t, a); len(p) != 2 {
		t.Fatalf("plugins = %+v", p)
	}

	writeFile(t, v1File(home), `["not an object"]`)
	if _, err := a.Plugins().List(context.Background()); !errors.As(err, &pe) {
		t.Fatalf("plugins err = %v, want a ParseError", err)
	}
}

// A server keeps keys artio does not model in Extra, and keys of the other
// shape too; a known key with an unexpected type lands in Extra.
func TestOpenCode_MCPUnknownAndMistypedKeys(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV2)
	writeFile(t, v2File(home), `{"plugins": [], "mcp": {"servers": {
  "a": {"type": "local", "command": "not-an-array", "enabled": false, "disabled": "yes",
        "environment": {"N": 1, "B": true, "Z": null, "O": {"k": "v"}}},
  "b": {"url": "https://b"},
  "c": {"command": ["c"]},
  "d": {"type": "sse", "url": "https://d"}
}}}`)
	got := listMCP(t, a)
	if len(got) != 4 {
		t.Fatalf("mcp = %+v", got)
	}
	want := domain.MCPServer{
		Name: "a", Transport: domain.TransportStdio, Enabled: ptr(true),
		// Every environment member is kept, stringified, so that masking
		// covers it.
		Env:   map[string]string{"N": "1", "B": "true", "Z": "", "O": `{"k":"v"}`},
		Extra: map[string]any{"command": "not-an-array", "enabled": false, "disabled": "yes"}, Scope: domain.ScopeUser,
	}
	if !reflect.DeepEqual(got[0], want) {
		t.Fatalf("a = %+v, want %+v", got[0], want)
	}
	if got[1].Transport != domain.TransportHTTP || got[2].Transport != domain.TransportStdio || got[3].Transport != domain.TransportSSE {
		t.Fatalf("transports = %q %q %q", got[1].Transport, got[2].Transport, got[3].Transport)
	}
}
