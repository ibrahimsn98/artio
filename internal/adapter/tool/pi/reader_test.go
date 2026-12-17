package pi

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

func TestPi_PackagesStringAndObject(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Plugin{
		{ID: "npm:@foo/pi-tools@1.0.0", Name: "@foo/pi-tools", Source: "npm:@foo/pi-tools@1.0.0", Version: "1.0.0", Scope: domain.ScopeUser},
		{ID: "git:github.com/u/r", Name: "git:github.com/u/r", Source: "git:github.com/u/r", Scope: domain.ScopeUser},
		{ID: "npm:bar", Name: "bar", Source: "npm:bar", Scope: domain.ScopeUser},
		{ID: "npm:baz@2.0.0", Name: "baz", Source: "npm:baz@2.0.0", Version: "2.0.0", Scope: domain.ScopeUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestPi_PackagesTolerant(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, agentDir(home)+"/settings.json", `{"packages": [
		"./local-pkg", "/abs/pkg", "https://github.com/e/p", "git:github.com/e/p@v1",
		{"source": ""}, {"nosource": 1}, 5, null, {"source": 7}, "npm:@s/p@^1.2.0"]}`)
	got, err := a.Plugins().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids, vers []string
	for _, p := range got {
		ids = append(ids, p.ID)
		vers = append(vers, p.Version)
	}
	wantIDs := []string{"./local-pkg", "/abs/pkg", "https://github.com/e/p", "git:github.com/e/p@v1", "npm:@s/p@^1.2.0"}
	wantVers := []string{"", "", "", "", "^1.2.0"}
	if !reflect.DeepEqual(ids, wantIDs) || !reflect.DeepEqual(vers, wantVers) {
		t.Fatalf("ids = %q, versions = %q", ids, vers)
	}
}

func TestPi_PackagesMissingAndBroken(t *testing.T) {
	a := New(testOptions(t, t.TempDir(), nil))
	if got, err := a.Plugins().List(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("missing settings: got %+v, %v", got, err)
	}
	b, home, _ := newTestAdapter(t)
	writeFile(t, agentDir(home)+"/settings.json", `{ broken`)
	var pe *fsx.ParseError
	if _, err := b.Plugins().List(context.Background()); !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a ParseError", err)
	}
}

func TestPi_Catalog(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.Plugins().Catalog(context.Background())
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestPi_Skills(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	got, err := a.Skills().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]domain.Skill{}
	for _, s := range got {
		byName[s.Name] = s
	}
	if len(got) != 2 {
		t.Fatalf("skills = %+v, want p1 and shared1 only", got)
	}
	if s := byName["p1"]; s.Origin != domain.OriginUser || s.Path != agentDir(home)+"/skills/p1" {
		t.Fatalf("p1 = %+v", s)
	}
	if s := byName["shared1"]; s.Origin != domain.OriginShared || s.Source == nil || s.Source.Repo != "owner/skills" {
		t.Fatalf("shared1 = %+v", s)
	}
	d, err := a.Skills().Get(context.Background(), "p1")
	if err != nil || d.Description != "Pi user skill." {
		t.Fatalf("detail = %+v, %v", d, err)
	}
	if _, err := a.Skills().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestPi_MCPRead(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	got, err := a.MCP().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.MCPServer{
		{
			Name: "local", Transport: domain.TransportStdio, Command: "npx", Args: []string{"-y", "some-server"},
			Env: map[string]string{"API_TOKEN": "tok-secret-1"}, Scope: domain.ScopeUser,
		},
		{Name: "off", Transport: domain.TransportStdio, Command: "off-server", Enabled: ptr(false), Scope: domain.ScopeUser},
		{
			Name: "remote", Transport: domain.TransportHTTP, URL: "https://example.com/mcp",
			Headers: map[string]string{"Authorization": "Bearer hdr-secret-2"},
			Extra: map[string]any{
				"oauth": map[string]any{"clientId": "pi-client", "clientSecret": "pi-oauth-secret-3"}, //nolint:gosec // G101: a synthetic fixture secret
				"auth":  map[string]any{"token": "pi-auth-secret-4"},                                  //nolint:gosec // G101: a synthetic fixture secret
			},
			SecretExtra: []string{"auth", "oauth"},
			Scope:       domain.ScopeUser,
		},
		{
			Name: "stream", Transport: domain.TransportHTTP, URL: "https://stream.example.com/mcp",
			Extra: map[string]any{"type": "streamable-http"}, Scope: domain.ScopeUser,
		},
		{
			Name: "tuned", Transport: domain.TransportStdio, Command: "tuned-server",
			Extra: map[string]any{"cwd": "/work/dir", "timeout": float64(120)}, Scope: domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	one, err := a.MCP().Get(context.Background(), "remote")
	if err != nil || one.Headers["Authorization"] != "Bearer hdr-secret-2" {
		t.Fatalf("Get = %+v, %v", one, err)
	}
	if _, err := a.MCP().Get(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestPi_MCPReadMissingAndBroken(t *testing.T) {
	a := New(testOptions(t, t.TempDir(), nil))
	if got, err := a.MCP().List(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
	b, home, _ := newTestAdapter(t)
	writeFile(t, agentDir(home)+"/mcp.json", `{ broken`)
	var pe *fsx.ParseError
	if _, err := b.MCP().List(context.Background()); !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a ParseError", err)
	}
}
