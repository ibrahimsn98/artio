package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

const (
	testPort   = 7777
	testHost   = "127.0.0.1:7777"
	testOrigin = "http://127.0.0.1:7777"
	// sessionValue is the per-launch value the fixture's server accepts.
	sessionValue = "fixture-session-value"
)

var testNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// fixture is a NewServer handler over one detected fake tool (pi) that
// supports every action, plus handles on its fake ports.
type fixture struct {
	app      *app.App
	mkt      *apptest.FakeMarketplaces
	plugins  *apptest.FakePlugins
	skills   *apptest.FakeSkills
	mcp      *apptest.FakeMCP
	updates  *apptest.FakeUpdates
	settings *apptest.FakeSettingsStore
	cache    *apptest.FakeUpdateCache
	dist     fstest.MapFS
	cfg      Config
	h        http.Handler
}

func allCaps() domain.Capabilities {
	caps := domain.Capabilities{}
	for _, k := range []domain.ResourceKind{domain.KindMarketplace, domain.KindPlugin, domain.KindSkill, domain.KindMCP} {
		caps[k] = map[domain.Action]domain.Capability{}
		for _, a := range []domain.Action{domain.ActList, domain.ActView, domain.ActAdd, domain.ActEdit,
			domain.ActRemove, domain.ActEnable, domain.ActDisable, domain.ActUpdate} {
			caps[k][a] = domain.Capability{Supported: true, Via: domain.ViaCLI}
		}
	}
	return caps
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		mkt: &apptest.FakeMarketplaces{Marketplaces: []domain.Marketplace{
			{Name: "m1", Scope: domain.ScopeUser},
			{Name: "git:github.com/u/r", Scope: domain.ScopeUser},
		}},
		plugins: &apptest.FakePlugins{
			Plugins: []domain.Plugin{
				{ID: "p1@m1", Name: "p1", Scope: domain.ScopeUser},
				{ID: "npm:@foo/pi-tools@1.0.0", Name: "pi-tools", Scope: domain.ScopeUser},
			},
			CatalogEntries: []domain.CatalogEntry{{Name: "c1", Marketplace: "m1"}},
		},
		skills: &apptest.FakeSkills{Skills: []domain.SkillDetail{
			{Skill: domain.Skill{Name: "s1", Origin: domain.OriginUser, Scope: domain.ScopeUser}, Body: "hello"},
		}},
		mcp: &apptest.FakeMCP{Servers: []domain.MCPServer{
			{Name: "gh", Transport: domain.TransportStdio, Command: "npx", Env: map[string]string{"TOKEN": "s3cret-value"}},
			{Name: "a/b", Transport: domain.TransportHTTP, URL: "https://x", Headers: map[string]string{"Authorization": "Bearer hidden"}},
			{Name: "x%2Fy", Transport: domain.TransportStdio, Command: "x"},
		}},
		updates: &apptest.FakeUpdates{Statuses: []domain.UpdateStatus{
			{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "p1@m1", State: domain.StateAvailable},
		}},
		settings: &apptest.FakeSettingsStore{Settings: domain.DefaultSettings(), FilePath: "/cfg/artio/config.json"},
		cache:    &apptest.FakeUpdateCache{},
		dist: fstest.MapFS{
			"index.html":    {Data: []byte("<!doctype html><title>artio</title>")},
			"assets/app.js": {Data: []byte("console.log(1)")},
		},
	}
	adapter := &apptest.FakeAdapter{
		Tool:             domain.Tool{ID: domain.Pi, Name: "Pi", Detected: true, Capabilities: allCaps()},
		MarketplacesPort: f.mkt,
		PluginsPort:      f.plugins,
		SkillsPort:       f.skills,
		MCPPort:          f.mcp,
		UpdatesPort:      f.updates,
	}
	f.app = app.New(app.NewRegistry(adapter), f.settings, f.cache, apptest.FixedClock{T: testNow})
	f.cfg = Config{Port: testPort, Token: sessionValue, DistFS: f.dist}
	f.h = NewServer(f.app, f.cfg)
	return f
}

// request builds a request that passes every check: allowed Host, the
// session cookie and, for unsafe methods, a same-origin Origin header.
// target may contain percent-escapes; they reach the server unchanged.
func request(method, target, body string) *http.Request {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	req.Host = testHost
	req.AddCookie(&http.Cookie{Name: "artio_session", Value: sessionValue}) //nolint:gosec // a request cookie sends only name=value
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", testOrigin)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// do sends an authorised request through the fixture's server.
func (f *fixture) do(method, target, body string) *httptest.ResponseRecorder {
	return serve(f.h, request(method, target, body))
}

// decodeJSON checks for a 200 JSON response and decodes it into v.
func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type %q, want application/json", ct)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
}

// decodeProblem checks for an RFC 9457 response with the given status and
// returns it.
func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder, status int) apidto.Problem {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type %q, want application/problem+json (body %q)", ct, rec.Body)
	}
	var p apidto.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode problem %s: %v", rec.Body, err)
	}
	if p.Status != status || !strings.HasPrefix(p.Type, "urn:artio:problem:") || p.Title == "" {
		t.Fatalf("malformed problem %+v", p)
	}
	return p
}
