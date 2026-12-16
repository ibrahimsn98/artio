package omp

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

func TestOMP_Marketplaces(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Marketplaces().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Marketplace{{
		Name:        "official",
		Source:      domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/official"},
		Location:    filepath.Join(home, ".omp", "plugins", "cache", "marketplaces", "official"),
		LastUpdated: mustTime(t, "2026-12-15T19:14:23.983Z"),
		Scope:       domain.ScopeUser,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestOMP_Marketplaces_SourceTypes(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, filepath.Join(home, ".omp", "marketplaces.json"), `{"version": 1, "marketplaces": [
  {"name": "d", "sourceType": "local", "sourceUri": "/srv/d", "catalogPath": "/x/d/marketplace.json"},
  {"name": "c", "sourceType": "url", "sourceUri": "https://example.com/c.json"},
  {"name": "b", "sourceType": "git", "sourceUri": "https://git.example.com/b.git"},
  {"name": "a", "sourceType": "github", "sourceUri": "owner/a"}
]}`)
	got, err := a.Marketplaces().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Marketplace{
		{Name: "a", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/a"}, Scope: domain.ScopeUser},
		{Name: "b", Source: domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/b.git"}, Scope: domain.ScopeUser},
		{Name: "c", Source: domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/c.json"}, Scope: domain.ScopeUser},
		{Name: "d", Source: domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/d"}, Location: "/x/d", Scope: domain.ScopeUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// The map form and the "source" key are tolerated fallbacks.
func TestOMP_Marketplaces_TolerantFallbacks(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, filepath.Join(home, ".omp", "marketplaces.json"), `{"version": 1, "marketplaces": {
  "m": {"source": {"source": "github", "repo": "owner/m"}, "catalogPath": "/x/m/marketplace.json"},
  "n": {"source": "/srv/n"}
}}`)
	got, err := a.Marketplaces().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Marketplace{
		{Name: "m", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m"}, Location: "/x/m", Scope: domain.ScopeUser},
		{Name: "n", Source: domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/n"}, Scope: domain.ScopeUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestOMP_Plugins_MarketplaceAndNPM(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Plugin{
		// An npm plugin: the ID is the whole package name, never split at its
		// scope's "@"; Source is the dependency spec.
		{ID: "@scope/pkg", Name: "@scope/pkg", Source: "1.2.3", Enabled: ptr(false), Scope: domain.ScopeUser},
		{
			ID: "gopls-lsp@official", Name: "gopls-lsp", Marketplace: "official", Version: "1.0.0",
			CommitSHA:   "1111111111111111111111111111111111111111",
			Enabled:     ptr(true),
			InstalledAt: mustTime(t, "2026-11-01T10:00:00.000Z"), UpdatedAt: mustTime(t, "2026-12-01T10:00:00.000Z"),
			Scope: domain.ScopeUser,
		},
		{ID: "superpowers", Name: "superpowers", Version: "7.0.2", Source: "^7.0.2", Enabled: ptr(true), Scope: domain.ScopeUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestOMP_Plugins_NotInLockHasNoEnabledState(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, filepath.Join(home, ".omp", "plugins", "omp-plugins.lock.json"), `{"plugins": {}}`)
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		if p.Enabled != nil {
			t.Errorf("%s Enabled = %v, want nil", p.ID, *p.Enabled)
		}
	}
}

func TestOMP_Catalog(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.Plugins().Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.CatalogEntry{
		{Name: "gopls-lsp", Marketplace: "official", Description: "Go language server.", Version: "1.1.0", Category: "development", Installed: true},
		{Name: "other", Marketplace: "official", Description: "Not installed.", Version: "0.1.0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestOMP_Skills(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Skills().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("skills = %+v, want s1 and the plugin's lsp", got)
	}
	s1, lsp := got[0], got[1]
	if s1.Name != "s1" || s1.Origin != domain.OriginUser || s1.ReadOnly || s1.Enabled != nil ||
		s1.Path != filepath.Join(home, ".omp", "agent", "skills", "s1") {
		t.Errorf("s1 = %+v", s1)
	}
	if lsp.Name != "lsp" || lsp.Origin != domain.OriginPlugin || !lsp.ReadOnly || lsp.PluginID != "gopls-lsp@official" {
		t.Errorf("lsp = %+v", lsp)
	}
	d, err := a.Skills().Get(context.Background(), "s1")
	if err != nil || d.Description != "User skill." || !strings.Contains(d.Body, "Body of s1.") {
		t.Fatalf("Get = %+v, %v", d, err)
	}
	if _, err := a.Skills().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}
}

func TestOMP_MCP_List(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.MCP().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.MCPServer{
		{
			Name: "docs", Transport: domain.TransportHTTP, URL: "https://mcp.example.com/mcp",
			Headers: map[string]string{"Authorization": "Bearer fixture-token"}, Scope: domain.ScopeUser,
		},
		{
			Name: "fs", Transport: domain.TransportStdio, Command: "npx",
			Args:  []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"},
			Env:   map[string]string{"API_KEY": "fixture-key"},
			Extra: map[string]any{"alwaysLoad": true, "timeout": float64(600000)}, Scope: domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	one, err := a.MCP().Get(context.Background(), "fs")
	if err != nil || !reflect.DeepEqual(one, want[1]) {
		t.Fatalf("Get = %+v, %v", one, err)
	}
	if _, err := a.MCP().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}
}

func TestOMP_FreshInstall_ListsEmpty(t *testing.T) {
	o := testOptions(t, t.TempDir(), nil)
	a := New(o)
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
}

func TestOMP_MCP_NoServersKey(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, filepath.Join(home, ".omp", "agent", "mcp.json"), `{"$schema": "x"}`)
	if v, err := a.MCP().List(context.Background()); err != nil || len(v) != 0 {
		t.Fatalf("mcp = %v, %v", v, err)
	}
}

func TestOMP_MalformedFilesNameTheFile(t *testing.T) {
	for _, tt := range []struct {
		file string
		list func(a *Adapter) error
	}{
		{"marketplaces.json", func(a *Adapter) error { _, err := a.Marketplaces().List(context.Background()); return err }},
		{filepath.Join("plugins", "installed_plugins.json"), func(a *Adapter) error { _, err := a.Plugins().List(context.Background()); return err }},
		{filepath.Join("plugins", "package.json"), func(a *Adapter) error { _, err := a.Plugins().List(context.Background()); return err }},
		{filepath.Join("plugins", "omp-plugins.lock.json"), func(a *Adapter) error { _, err := a.Plugins().List(context.Background()); return err }},
		{filepath.Join("agent", "mcp.json"), func(a *Adapter) error { _, err := a.MCP().List(context.Background()); return err }},
	} {
		t.Run(tt.file, func(t *testing.T) {
			a, home, _ := newTestAdapter(t)
			p := filepath.Join(home, ".omp", tt.file)
			writeFile(t, p, `{ nope`)
			err := tt.list(a)
			var pe *fsx.ParseError
			if !errors.As(err, &pe) || pe.Path != p {
				t.Fatalf("err = %v, want a ParseError naming %s", err, p)
			}
		})
	}
}

func TestOMP_InstalledPluginsUnknownVersion(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, filepath.Join(home, ".omp", "plugins", "installed_plugins.json"), `{"version": 1, "plugins": {}}`)
	if _, err := a.Plugins().List(context.Background()); err == nil || !strings.Contains(err.Error(), "installed_plugins.json") {
		t.Fatalf("err = %v, want an error naming installed_plugins.json", err)
	}
	// The other resources keep working.
	if _, err := a.MCP().List(context.Background()); err != nil {
		t.Fatalf("mcp err = %v", err)
	}
}
