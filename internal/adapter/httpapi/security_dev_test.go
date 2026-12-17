//go:build dev

package httpapi

import (
	"net/http"
	"testing"
)

// In a dev build, Config.Dev adds the Vite dev server to the Host and Origin
// allowlists; the session cookie is still required.
func TestDev_ViteOriginAllowedWithCookie(t *testing.T) {
	f := newFixture(t)
	h := NewServer(f.app, Config{Port: testPort, Token: sessionValue, DistFS: f.dist, Dev: true})

	req := request(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
	req.Host = "localhost:5173"
	req.Header.Set("Origin", "http://localhost:5173")
	if rec := serve(h, req); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}

	req = request(http.MethodGet, "/api/v1/tools", "")
	req.Host = "localhost:5173"
	req.Header.Del("Cookie")
	decodeProblem(t, serve(h, req), http.StatusUnauthorized)

	req = request(http.MethodGet, "/api/v1/tools", "")
	req.Host = "127.0.0.1:5173"
	decodeProblem(t, serve(h, req), http.StatusForbidden)
}

func TestDev_ViteOriginNeedsDevFlag(t *testing.T) {
	f := newFixture(t)
	req := request(http.MethodGet, "/api/v1/tools", "")
	req.Host = "localhost:5173"
	decodeProblem(t, serve(f.h, req), http.StatusForbidden)
}
