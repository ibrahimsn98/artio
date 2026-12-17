//go:build dev

package httpapi

import (
	"net/http"
	"testing"
)

const devLoginToken = loginToken + "-dev"

func devServer(f *fixture) http.Handler {
	return NewServer(f.app, Config{Port: testPort, Token: loginToken, DevToken: devLoginToken, DistFS: f.dist, Dev: true})
}

// In a dev build, Config.Dev adds the Vite dev server to the Host and Origin
// allowlists; a session is still required.
func TestDev_ViteOriginAllowedWithCookie(t *testing.T) {
	f := newFixture(t)
	h := devServer(f)
	rec := authGetAt(h, "localhost:5173", devLoginToken, "")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("dev login: %d %s", rec.Code, rec.Body)
	}
	session := sessionFrom(t, rec)

	req := authed(session, http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
	req.Host = "localhost:5173"
	req.Header.Set("Origin", "http://localhost:5173")
	if rec := serve(h, req); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}

	req = authed(session, http.MethodGet, "/api/v1/tools", "")
	req.Host = "localhost:5173"
	req.Header.Del("Cookie")
	decodeProblem(t, serve(h, req), http.StatusUnauthorized)

	req = authed(session, http.MethodGet, "/api/v1/tools", "")
	req.Host = "127.0.0.1:5173"
	decodeProblem(t, serve(h, req), http.StatusForbidden)
}

// TestDev_TokensAreIndependentlySingleUse: the main and the dev login link
// each work once and each mint their own session.
func TestDev_TokensAreIndependentlySingleUse(t *testing.T) {
	f := newFixture(t)
	h := devServer(f)

	main := login(t, h, loginToken)
	if rec := authGet(h, loginToken, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("main link reused: %d", rec.Code)
	}
	// Spending the main link left the dev link unused.
	rec := authGetAt(h, "localhost:5173", devLoginToken, "")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("dev login: %d %s", rec.Code, rec.Body)
	}
	dev := sessionFrom(t, rec)
	if p := decodeProblem(t, authGetAt(h, "localhost:5173", devLoginToken, ""), http.StatusUnauthorized); p.Detail != usedLinkDetail {
		t.Fatalf("dev link reused: %+v", p)
	}
	if main == dev || main == loginToken || dev == devLoginToken {
		t.Fatal("sessions must be fresh and distinct")
	}
	for _, s := range []string{main, dev} {
		decodeJSON(t, serve(h, authed(s, http.MethodGet, "/api/v1/tools", "")), new([]any))
	}
	// Neither token is a session.
	for _, tok := range []string{loginToken, devLoginToken} {
		decodeProblem(t, serve(h, authed(tok, http.MethodGet, "/api/v1/tools", "")), http.StatusUnauthorized)
	}
}

func TestDev_ViteOriginNeedsDevFlag(t *testing.T) {
	f := newFixture(t)
	req := f.request(http.MethodGet, "/api/v1/tools", "")
	req.Host = "localhost:5173"
	decodeProblem(t, serve(f.h, req), http.StatusForbidden)

	// Without Dev the dev token is no login link either.
	h := NewServer(f.app, Config{Port: testPort, Token: loginToken, DevToken: devLoginToken, DistFS: f.dist})
	decodeProblem(t, authGet(h, devLoginToken, ""), http.StatusUnauthorized)
}
