package claudecode

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

func ptr(b bool) *bool { return &b }

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func TestClaude_Marketplaces_IncludesDeclaredOnly(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Marketplaces().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Marketplace{
		{
			Name:        "m1",
			Source:      domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1"},
			Location:    filepath.Join(home, ".claude", "plugins", "marketplaces", "m1"),
			LastUpdated: mustTime(t, "2026-12-15T19:14:23.983Z"),
			AutoUpdate:  true,
			Scope:       domain.ScopeUser,
		},
		{
			Name:   "team",
			Source: domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/team/plugins.git"},
			Scope:  domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestClaude_Plugins_EnabledFromSettings(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Plugin{
		{
			ID: "p1@m1", Name: "p1", Marketplace: "m1", Version: "1.0.0",
			CommitSHA: "1111111111111111111111111111111111111111", Enabled: ptr(true),
			InstalledAt: mustTime(t, "2026-11-01T10:00:00.000Z"), UpdatedAt: mustTime(t, "2026-12-01T10:00:00.000Z"),
			Scope: domain.ScopeUser,
		},
		{
			ID: "p2@m1", Name: "p2", Marketplace: "m1", Version: "2.0.0",
			CommitSHA: "2222222222222222222222222222222222222222", Enabled: ptr(false),
			InstalledAt: mustTime(t, "2026-11-02T10:00:00.000Z"), UpdatedAt: mustTime(t, "2026-11-02T10:00:00.000Z"),
			Scope: domain.ScopeUser,
		},
		{
			// Not in enabledPlugins: Enabled stays nil. Only its user-scope
			// install is listed.
			ID: "p3@m1", Name: "p3", Marketplace: "m1", Version: "unknown",
			CommitSHA:   "3333333333333333333333333333333333333333",
			InstalledAt: mustTime(t, "2026-11-03T10:00:00.000Z"), UpdatedAt: mustTime(t, "2026-11-04T10:00:00.000Z"),
			Scope: domain.ScopeUser,
		},
		// p4@m1 is installed at project scope only and is not listed.
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestClaude_InstalledPluginsUnknownVersion(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	p := filepath.Join(home, ".claude", "plugins", "installed_plugins.json")
	writeFile(t, p, `{"version": 3, "plugins": {}}`)

	_, err := a.Plugins().List(context.Background())
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || !strings.Contains(err.Error(), "installed_plugins.json") {
		t.Fatalf("Plugins().List err = %v, want a parse error naming installed_plugins.json", err)
	}
	if _, err := a.Plugins().Catalog(context.Background()); err == nil || !strings.Contains(err.Error(), "installed_plugins.json") {
		t.Fatalf("Catalog err = %v, want an error naming installed_plugins.json", err)
	}

	skills, err := a.Skills().List(context.Background())
	if err != nil {
		t.Fatalf("Skills().List: %v", err)
	}
	if names := skillNames(skills); !reflect.DeepEqual(names, []string{"s1", "s2"}) {
		t.Fatalf("skills = %v, want the user and shared skills without plugin skills", names)
	}
	if _, err := a.MCP().List(context.Background()); err != nil {
		t.Fatalf("MCP().List: %v", err)
	}
	if _, err := a.Marketplaces().List(context.Background()); err != nil {
		t.Fatalf("Marketplaces().List: %v", err)
	}
}

func TestClaude_MalformedFilesNameTheFile(t *testing.T) {
	tests := []struct {
		file string
		list func(a *Adapter) error
	}{
		{filepath.Join(".claude", "settings.json"), func(a *Adapter) error {
			_, err := a.Plugins().List(context.Background())
			return err
		}},
		{filepath.Join(".claude", "plugins", "known_marketplaces.json"), func(a *Adapter) error {
			_, err := a.Marketplaces().List(context.Background())
			return err
		}},
		{".claude.json", func(a *Adapter) error {
			_, err := a.MCP().List(context.Background())
			return err
		}},
		{filepath.Join(".claude", "plugins", "marketplaces", "m1", ".claude-plugin", "marketplace.json"), func(a *Adapter) error {
			_, err := a.Plugins().Catalog(context.Background())
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			a, home, _ := newTestAdapter(t)
			p := filepath.Join(home, tt.file)
			writeFile(t, p, `{"broken": `)
			err := tt.list(a)
			if err == nil || !strings.Contains(err.Error(), p) {
				t.Fatalf("err = %v, want an error naming %s", err, p)
			}
		})
	}
}

func TestClaude_FreshInstall_EmptyLists(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude.json"), `{"numStartups": 1}`)
	writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{}`)
	a := New(testOptions(t, home, nil))
	ctx := context.Background()
	mkts, err := a.Marketplaces().List(ctx)
	if err != nil || len(mkts) != 0 {
		t.Fatalf("marketplaces = %v, %v", mkts, err)
	}
	plugins, err := a.Plugins().List(ctx)
	if err != nil || len(plugins) != 0 {
		t.Fatalf("plugins = %v, %v", plugins, err)
	}
	catalog, err := a.Plugins().Catalog(ctx)
	if err != nil || len(catalog) != 0 {
		t.Fatalf("catalog = %v, %v", catalog, err)
	}
	skills, err := a.Skills().List(ctx)
	if err != nil || len(skills) != 0 {
		t.Fatalf("skills = %v, %v", skills, err)
	}
	servers, err := a.MCP().List(ctx)
	if err != nil || len(servers) != 0 {
		t.Fatalf("mcp = %v, %v", servers, err)
	}

	empty := New(testOptions(t, t.TempDir(), nil)) // no files at all
	if _, err := empty.MCP().List(ctx); err != nil {
		t.Fatalf("mcp without .claude.json: %v", err)
	}
	if _, err := empty.Plugins().List(ctx); err != nil {
		t.Fatalf("plugins without any file: %v", err)
	}
}

func TestClaude_Catalog_MarksInstalled(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.Plugins().Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// "team" is declared in settings only and has no local copy: skipped.
	want := []domain.CatalogEntry{
		{Name: "p1", Marketplace: "m1", Description: "First plugin.", Version: "1.1.0", Category: "development", Installed: true},
		{Name: "p2", Marketplace: "m1", Description: "Second plugin.", Version: "2.0.0", Installed: true},
		{Name: "p3", Marketplace: "m1", Description: "Lives on GitHub, no version.", Installed: true},
		{Name: "p5", Marketplace: "m1", Description: "Not installed.", Version: "0.1.0", Category: "productivity"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func skillNames(skills []domain.Skill) []string {
	out := make([]string, len(skills))
	for i, s := range skills {
		out[i] = s.Name
	}
	return out
}

func TestClaude_Skills_OriginsAndOverrides(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Skills().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	skillsDir := filepath.Join(home, ".claude", "skills")
	want := []domain.Skill{
		{
			Name: "s1", Description: "User skill, turned off in settings.", Path: filepath.Join(skillsDir, "s1"),
			Origin: domain.OriginUser, Enabled: ptr(false), Scope: domain.ScopeUser,
		},
		{
			Name: "s2", Description: "Shared skill installed by the skills CLI.", Path: filepath.Join(skillsDir, "s2"),
			Target: filepath.Join(home, ".agents", "skills", "s2"), Symlink: true,
			Origin: domain.OriginShared, Enabled: ptr(true), Scope: domain.ScopeUser,
			Source: &domain.SkillSource{
				Repo: "owner/skills", URL: "https://github.com/owner/skills.git",
				Commit: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			},
		},
		{
			Name: "ps", Description: "Skill shipped by plugin p1.",
			Path:   filepath.Join(home, ".claude", "plugins", "cache", "m1", "p1", "1.0.0", "skills", "ps"),
			Origin: domain.OriginPlugin, PluginID: "p1@m1", ReadOnly: true, Enabled: ptr(true), Scope: domain.ScopeUser,
			Usage: &domain.Usage{Count: 12, LastUsed: mustTime(t, "2025-12-16T12:00:00.123Z")},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// usageByPath maps each listed skill's path to its usage. Names are no key: a
// user skill and a plugin's can share one.
func usageByPath(t *testing.T, a *Adapter) map[string]*domain.Usage {
	t.Helper()
	skills, err := a.Skills().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]*domain.Usage, len(skills))
	for _, s := range skills {
		out[s.Path] = s.Usage
	}
	return out
}

func TestClaude_Skills_Usage(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	userPS := filepath.Join(home, ".claude", "skills", "ps")
	writeFile(t, filepath.Join(userPS, "SKILL.md"), "---\nname: ps\ndescription: Same name as the plugin's.\n---\n")
	writeFile(t, filepath.Join(home, ".claude.json"), `{"skillUsage": {
		"ps": {"usageCount": 1, "lastUsedAt": 1765800000000},
		"p1:ps": {"usageCount": 12, "lastUsedAt": 1765886400123},
		"p1:s1": {"usageCount": 3, "lastUsedAt": 1765886400000},
		"removed": {"usageCount": 4, "lastUsedAt": 1765886400000}
	}}`)
	want := map[string]*domain.Usage{
		userPS: {Count: 1, LastUsed: mustTime(t, "2025-12-15T12:00:00Z")},
		filepath.Join(home, ".claude", "plugins", "cache", "m1", "p1", "1.0.0", "skills", "ps"): {
			Count: 12, LastUsed: mustTime(t, "2025-12-16T12:00:00.123Z"),
		},
		filepath.Join(home, ".claude", "skills", "s1"): nil,
		filepath.Join(home, ".claude", "skills", "s2"): nil,
	}
	if got := usageByPath(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// The record is Claude Code's own and undocumented: whatever becomes of it,
// the skills and the MCP servers in the same file must still be listed.
func TestClaude_Skills_UsageIsBestEffort(t *testing.T) {
	for name, content := range map[string]string{
		"no record":      `{"mcpServers": {"fs": {"command": "npx"}}}`,
		"not an object":  `{"mcpServers": {"fs": {"command": "npx"}}, "skillUsage": [1]}`,
		"entry of text":  `{"mcpServers": {"fs": {"command": "npx"}}, "skillUsage": {"s1": "often", "s2": {"usageCount": 1, "lastUsedAt": 1765886400000}}}`,
		"time as text":   `{"mcpServers": {"fs": {"command": "npx"}}, "skillUsage": {"s1": {"usageCount": 1, "lastUsedAt": "today"}}}`,
		"never used":     `{"mcpServers": {"fs": {"command": "npx"}}, "skillUsage": {"s1": {"usageCount": 0, "lastUsedAt": 1765886400000}}}`,
		"without a time": `{"mcpServers": {"fs": {"command": "npx"}}, "skillUsage": {"s1": {"usageCount": 2}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t)
			writeFile(t, filepath.Join(home, ".claude.json"), content)
			usage := usageByPath(t, a)
			if len(usage) != 3 {
				t.Fatalf("%d skills, want 3", len(usage))
			}
			for path, u := range usage {
				if u != nil {
					t.Errorf("%s has usage %+v, want none", path, u)
				}
			}
			if servers, err := a.MCP().List(context.Background()); err != nil || len(servers) != 1 {
				t.Errorf("mcp servers = %v, %v; want one", servers, err)
			}
		})
	}
	t.Run("broken file", func(t *testing.T) {
		a, home, _ := newTestAdapter(t)
		writeFile(t, filepath.Join(home, ".claude.json"), `{"skillUsage": {`)
		if usage := usageByPath(t, a); len(usage) != 3 {
			t.Fatalf("%d skills, want 3", len(usage))
		}
	})
}

func TestClaude_Skills_Get(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	d, err := a.Skills().Get(context.Background(), "ps")
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "ps" || !d.ReadOnly || d.PluginID != "p1@m1" || d.Frontmatter["name"] != "ps" || !strings.Contains(d.Body, "Body of ps.") {
		t.Fatalf("detail = %+v", d)
	}
	if _, err := a.Skills().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestClaude_MCP_List(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.MCP().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Sorted by name; the project-scoped server is out of scope.
	if names := mcpNames(got); !reflect.DeepEqual(names, []string{"docs", "fs", "plain"}) {
		t.Fatalf("names = %v", names)
	}
	docs, fs, plain := got[0], got[1], got[2]
	wantDocs := domain.MCPServer{
		Name: "docs", Transport: domain.TransportHTTP, URL: "https://mcp.example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer fixture-token"}, Scope: domain.ScopeUser,
	}
	if !reflect.DeepEqual(docs, wantDocs) {
		t.Errorf("docs = %+v, want %+v", docs, wantDocs)
	}
	if fs.Transport != domain.TransportStdio || fs.Command != "npx" ||
		!reflect.DeepEqual(fs.Args, []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"}) ||
		!reflect.DeepEqual(fs.Env, map[string]string{"API_KEY": "fixture-key"}) || fs.Enabled != nil {
		t.Errorf("fs = %+v", fs)
	}
	if fs.Extra["alwaysLoad"] != true || fs.Extra["timeout"] == nil || len(fs.Extra) != 2 {
		t.Errorf("fs extra = %#v, want alwaysLoad and timeout kept", fs.Extra)
	}
	if plain.Transport != domain.TransportStdio || plain.Command != "plain-server" {
		t.Errorf("plain = %+v", plain)
	}

	srv, err := a.MCP().Get(context.Background(), "docs")
	if err != nil || !reflect.DeepEqual(srv, wantDocs) {
		t.Fatalf("Get = %+v, %v", srv, err)
	}
	if _, err := a.MCP().Get(context.Background(), "project-only"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get project-only err = %v, want ErrNotFound", err)
	}
}

func mcpNames(servers []domain.MCPServer) []string {
	out := make([]string, len(servers))
	for i, s := range servers {
		out[i] = s.Name
	}
	return out
}
