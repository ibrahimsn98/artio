//go:build !dev

package httpapi

import (
	"net/http"
	"testing"
)

// A release build ignores Config.Dev and Config.DevToken: the Vite dev
// server stays foreign and the dev token logs nobody in.
func TestRelease_DevConfigIgnored(t *testing.T) {
	f := newFixture(t)
	devToken := loginToken + "-dev"
	h := NewServer(f.app, Config{Port: testPort, Token: loginToken, DevToken: devToken, DistFS: f.dist, Dev: true})
	session := login(t, h, loginToken)

	req := authed(session, http.MethodGet, "/api/v1/tools", "")
	req.Host = "localhost:5173"
	decodeProblem(t, serve(h, req), http.StatusForbidden)

	req = authed(session, http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
	req.Header.Set("Origin", "http://localhost:5173")
	decodeProblem(t, serve(h, req), http.StatusForbidden)

	p := decodeProblem(t, authGet(h, devToken, ""), http.StatusUnauthorized)
	if p.Detail != "invalid or missing token" {
		t.Fatalf("detail %q", p.Detail)
	}
}
