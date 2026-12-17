package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const indexHTML = "<!doctype html><title>artio</title>"

// spaGet requests target with an allowed Host and no session cookie: the UI
// itself holds no data and needs none.
func spaGet(h http.Handler, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = testHost
	return serve(h, req)
}

func TestSPA_FallbackServesIndex(t *testing.T) {
	f := newFixture(t)
	for _, target := range []string{
		"/",
		"/index.html",
		"/tools/omp/plugins",
		"/settings",
		// Client routes whose ids hold dots and encoded slashes.
		"/tools/pi/plugins/npm:@foo%2Fpi-tools@1.0.0",
		"/tools/omp/mcp-servers/a.b",
	} {
		rec := spaGet(f.h, target)
		if rec.Code != http.StatusOK || rec.Body.String() != indexHTML {
			t.Errorf("%s: status %d body %q, want index.html", target, rec.Code, rec.Body)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("%s: Content-Type %q", target, ct)
		}
	}
}

func TestSPA_ServesAsset(t *testing.T) {
	f := newFixture(t)
	rec := spaGet(f.h, "/assets/app.js")
	if rec.Code != http.StatusOK || rec.Body.String() != "console.log(1)" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("Content-Type %q", ct)
	}
}

// The built UI's root files, such as public/favicon.svg, are served like
// assets: before any session exists (the login page needs its icon) and
// with the type of their extension.
func TestSPA_ServesFavicon(t *testing.T) {
	f := newFixture(t)
	f.dist["favicon.svg"] = &fstest.MapFile{Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}
	rec := spaGet(f.h, "/favicon.svg")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<svg") {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Fatalf("Content-Type %q, want image/svg+xml", ct)
	}
}

func TestSPA_AssetNotFound404(t *testing.T) {
	f := newFixture(t)
	for _, target := range []string{"/assets/x.js", "/assets/deep/x.css", "/favicon.ico", "/assets/", "/assets"} {
		rec := spaGet(f.h, target)
		decodeProblem(t, rec, http.StatusNotFound)
		if strings.Contains(rec.Body.String(), indexHTML) {
			t.Errorf("%s: served index.html", target)
		}
	}
}

func TestSPA_PlaceholderWhenNotBuilt(t *testing.T) {
	f := newFixture(t)
	for name, dist := range map[string]fstest.MapFS{
		"empty":         {},
		"gitkeep only":  {".gitkeep": {}},
		"assets, no ui": {"assets/app.js": {Data: []byte("x")}},
	} {
		h := NewServer(f.app, Config{Port: testPort, Token: loginToken, DistFS: dist})
		for _, target := range []string{"/", "/tools/omp/plugins"} {
			rec := spaGet(h, target)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "UI not built — run make web") {
				t.Errorf("%s %s: status %d body %q", name, target, rec.Code, rec.Body)
			}
		}
	}
	h := NewServer(f.app, Config{Port: testPort, Token: loginToken})
	if rec := spaGet(h, "/"); !strings.Contains(rec.Body.String(), "UI not built — run make web") {
		t.Fatalf("nil DistFS: %q", rec.Body)
	}
}

// TestSPA_NeverCoversAPI: an unknown API path is a 404 problem, also when
// it is spelled so that it misses the /api/ route.
func TestSPA_NeverCoversAPI(t *testing.T) {
	f := newFixture(t)
	for _, target := range []string{"/api/v1/nope", "/api", "/api/", "/api%2Fv1/tools", "/api%2Fv1%2Fnope"} {
		rec := f.do(http.MethodGet, target, "")
		if strings.Contains(rec.Body.String(), indexHTML) {
			t.Errorf("%s: served the SPA index", target)
			continue
		}
		decodeProblem(t, rec, http.StatusNotFound)
	}
	// And a real API route is the API, not the UI.
	var v []any
	decodeJSON(t, f.do(http.MethodGet, "/api/v1/tools", ""), &v)
}

func TestSPA_OnlyGET(t *testing.T) {
	f := newFixture(t)
	req := f.request(http.MethodPost, "/tools/omp/plugins", "")
	rec := serve(f.h, req)
	decodeProblem(t, rec, http.StatusMethodNotAllowed)
	if rec.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("Allow %q", rec.Header().Get("Allow"))
	}
	req = f.request(http.MethodPost, "/", "")
	req.Header.Del("Origin")
	decodeProblem(t, serve(f.h, req), http.StatusForbidden)
}

func TestSPA_ContentSecurityPolicy(t *testing.T) {
	const want = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; " +
		"frame-ancestors 'none'; form-action 'self'"
	f := newFixture(t)
	notBuilt := NewServer(f.app, Config{Port: testPort, Token: loginToken})
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"index":                spaGet(f.h, "/"),
		"index.html":           spaGet(f.h, "/index.html"),
		"client route":         spaGet(f.h, "/tools/omp/plugins"),
		"placeholder":          spaGet(notBuilt, "/"),
		"placeholder on route": spaGet(notBuilt, "/settings"),
	} {
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", name, rec.Code)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != want {
			t.Errorf("%s: Content-Security-Policy %q", name, got)
		}
	}
}
