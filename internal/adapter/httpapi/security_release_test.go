//go:build !dev

package httpapi

import (
	"net/http"
	"testing"
)

// A release build ignores Config.Dev: the Vite dev server stays foreign.
func TestRelease_DevConfigIgnored(t *testing.T) {
	f := newFixture(t)
	h := NewServer(f.app, Config{Port: testPort, Token: sessionValue, DistFS: f.dist, Dev: true})

	req := request(http.MethodGet, "/api/v1/tools", "")
	req.Host = "localhost:5173"
	decodeProblem(t, serve(h, req), http.StatusForbidden)

	req = request(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
	req.Header.Set("Origin", "http://localhost:5173")
	decodeProblem(t, serve(h, req), http.StatusForbidden)
}
