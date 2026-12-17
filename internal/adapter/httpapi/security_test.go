package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuth_SetsCookieAndRedirects(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/auth?token="+sessionValue, nil)
	req.Host = testHost
	rec := serve(f.h, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("status %d Location %q, want 303 to /", rec.Code, rec.Header().Get("Location"))
	}
	if got, want := rec.Header().Get("Set-Cookie"), "artio_session="+sessionValue+"; Path=/; HttpOnly; SameSite=Strict"; got != want {
		t.Fatalf("Set-Cookie %q, want %q", got, want)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control %q", cc)
	}
	if strings.Contains(rec.Body.String(), sessionValue) {
		t.Fatalf("body echoes the token: %q", rec.Body)
	}
}

func TestAuth_BadToken401(t *testing.T) {
	f := newFixture(t)
	for _, target := range []string{
		"/auth",
		"/auth?token=",
		"/auth?token=guess-value",
		"/auth?token=" + sessionValue + "x",
		"/auth?token=" + sessionValue[:len(sessionValue)-1],
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = testHost
		rec := serve(f.h, req)
		p := decodeProblem(t, rec, http.StatusUnauthorized)
		if p.Type != "urn:artio:problem:unauthorized" {
			t.Errorf("%s: type %q", target, p.Type)
		}
		if sc := rec.Header().Get("Set-Cookie"); sc != "" {
			t.Errorf("%s: set a cookie %q", target, sc)
		}
		if strings.Contains(rec.Body.String(), "guess-value") || strings.Contains(rec.Body.String(), sessionValue[:8]) {
			t.Errorf("%s: body echoes a token: %q", target, rec.Body)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control %q", target, cc)
		}
	}
}

func TestAuth_OnlyGET(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodPost, "/auth?token="+sessionValue, nil)
	req.Host = testHost
	decodeProblem(t, serve(f.h, req), http.StatusForbidden) // no Origin

	req = httptest.NewRequest(http.MethodPost, "/auth?token="+sessionValue, nil)
	req.Host = testHost
	req.Header.Set("Origin", testOrigin)
	rec := serve(f.h, req)
	decodeProblem(t, rec, http.StatusMethodNotAllowed)
	if rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("headers %v", rec.Header())
	}
}

func TestAPI_NoCookie401(t *testing.T) {
	f := newFixture(t)
	for name, cookie := range map[string]string{
		"none":         "",
		"empty":        "artio_session=",
		"wrong":        "artio_session=fixture-session-valuX",
		"prefix":       "artio_session=" + sessionValue[:5],
		"other cookie": "session=" + sessionValue,
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/tools", nil)
		req.Host = testHost
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		rec := serve(f.h, req)
		p := decodeProblem(t, rec, http.StatusUnauthorized)
		if p.Type != "urn:artio:problem:unauthorized" {
			t.Errorf("%s: type %q", name, p.Type)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control %q", name, cc)
		}
	}
}

func TestHost_Foreign403(t *testing.T) {
	f := newFixture(t)
	for _, host := range []string{"evil.com:7777", "evil.com", "127.0.0.1", "127.0.0.1:7778", "localhost:5173", "[::1]:7777", "127.0.0.1.evil.com:7777", ""} {
		for _, target := range []string{"/api/v1/tools", "/auth?token=" + sessionValue, "/", "/tools/omp/plugins"} {
			req := request(http.MethodGet, target, "")
			req.Host = host
			rec := serve(f.h, req)
			p := decodeProblem(t, rec, http.StatusForbidden)
			if p.Type != "urn:artio:problem:forbidden" {
				t.Errorf("%s %s: type %q", host, target, p.Type)
			}
			if rec.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s %s: set a cookie", host, target)
			}
		}
	}
}

func TestHost_AllowedHosts(t *testing.T) {
	f := newFixture(t)
	for _, host := range []string{"127.0.0.1:7777", "localhost:7777", "LOCALHOST:7777"} {
		req := request(http.MethodGet, "/api/v1/tools", "")
		req.Host = host
		if rec := serve(f.h, req); rec.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", host, rec.Code, rec.Body)
		}
	}
}

func TestOrigin_ForeignPost403(t *testing.T) {
	f := newFixture(t)
	for _, origin := range []string{"http://evil.com", "null", "http://127.0.0.1:7778", "https://127.0.0.1:7777", "http://localhost:5173", "http://127.0.0.1:7777/"} {
		req := request(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
		req.Header.Set("Origin", origin)
		p := decodeProblem(t, serve(f.h, req), http.StatusForbidden)
		if p.Type != "urn:artio:problem:forbidden" {
			t.Errorf("%s: type %q", origin, p.Type)
		}
	}
	if calls := f.plugins.CallLog(); len(calls) != 0 {
		t.Fatalf("a cross-origin request reached the port: %q", calls)
	}
}

func TestOrigin_MissingPost403(t *testing.T) {
	f := newFixture(t)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
		req := request(method, "/api/v1/tools/pi/mcp-servers/gh", `{"name":"gh","transport":"stdio","command":"x"}`)
		req.Header.Del("Origin")
		decodeProblem(t, serve(f.h, req), http.StatusForbidden)
	}
	if calls := f.mcp.CallLog(); len(calls) != 0 {
		t.Fatalf("an origin-less request reached the port: %q", calls)
	}
}

func TestOrigin_AllowedOrigins(t *testing.T) {
	f := newFixture(t)
	for _, origin := range []string{"http://127.0.0.1:7777", "http://localhost:7777"} {
		req := request(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
		req.Header.Set("Origin", origin)
		if rec := serve(f.h, req); rec.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", origin, rec.Code, rec.Body)
		}
	}
}

// TestSecurity_Order checks hostCheck → cookieAuth → originCheck on /api.
func TestSecurity_Order(t *testing.T) {
	f := newFixture(t)
	req := request(http.MethodPost, "/api/v1/updates/check", "")
	req.Host = "evil.com:7777"
	req.Header.Del("Cookie")
	req.Header.Set("Origin", "http://evil.com")
	decodeProblem(t, serve(f.h, req), http.StatusForbidden) // host first

	req = request(http.MethodPost, "/api/v1/updates/check", "")
	req.Header.Del("Cookie")
	req.Header.Set("Origin", "http://evil.com")
	decodeProblem(t, serve(f.h, req), http.StatusUnauthorized) // then the cookie

	req = request(http.MethodPost, "/api/v1/updates/check", "")
	req.Header.Set("Origin", "http://evil.com")
	decodeProblem(t, serve(f.h, req), http.StatusForbidden) // then the origin
}

func TestSecurity_EmptyServerTokenAcceptsNothing(t *testing.T) {
	f := newFixture(t)
	h := NewServer(f.app, Config{Port: testPort, Token: "", DistFS: f.dist})

	req := httptest.NewRequest(http.MethodGet, "/auth?token=", nil)
	req.Host = testHost
	decodeProblem(t, serve(h, req), http.StatusUnauthorized)

	req = request(http.MethodGet, "/api/v1/tools", "")
	req.Header.Set("Cookie", "artio_session=")
	decodeProblem(t, serve(h, req), http.StatusUnauthorized)
}

func TestSecurity_NoStoreAndHeaders(t *testing.T) {
	f := newFixture(t)
	rec := f.do(http.MethodGet, "/api/v1/tools", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("headers %v", rec.Header())
	}
}

func TestNewToken(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		tok, err := NewToken()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.RawURLEncoding.DecodeString(tok)
		if err != nil || len(raw) != 32 {
			t.Fatalf("token %q: %d bytes, %v", tok, len(raw), err)
		}
		if seen[tok] {
			t.Fatalf("repeated token %q", tok)
		}
		seen[tok] = true
	}
}
