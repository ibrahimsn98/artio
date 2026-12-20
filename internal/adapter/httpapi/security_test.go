package httpapi

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// usedLinkDetail is the problem detail for a login link that was spent.
const usedLinkDetail = "this login link was already used; restart artio serve for a new one"

// TestAuth_SetsCookieAndRedirects: the first exchange sets a fresh random
// session id, never the login token, and redirects to the UI.
func TestAuth_SetsCookieAndRedirects(t *testing.T) {
	f := newFixture(t)
	h := NewServer(f.app, f.cfg) // a fresh launch: its token is unused
	rec := authGet(h, loginToken, "")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("status %d Location %q, want 303 to /", rec.Code, rec.Header().Get("Location"))
	}
	sc := rec.Header().Get("Set-Cookie")
	m := regexp.MustCompile(`^artio_session_7777=([A-Za-z0-9_-]{43}); Path=/; HttpOnly; SameSite=Strict$`).FindStringSubmatch(sc)
	if m == nil {
		t.Fatalf("Set-Cookie %q, want artio_session_7777=<43 base64url chars>; Path=/; HttpOnly; SameSite=Strict", sc)
	}
	if m[1] == loginToken || strings.Contains(m[1], loginToken) {
		t.Fatal("the session cookie is the login token")
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control %q", cc)
	}
	if strings.Contains(rec.Body.String(), loginToken) || strings.Contains(rec.Body.String(), m[1]) {
		t.Fatalf("body echoes the token or the session: %q", rec.Body)
	}
	if other := login(t, NewServer(f.app, f.cfg), loginToken); other == m[1] {
		t.Fatal("two launches issued the same session id")
	}
}

func TestAuth_SecondUseWithoutCookie401(t *testing.T) {
	f := newFixture(t) // already logged in once
	for _, cookie := range []string{"", loginToken, "not-a-session"} {
		rec := authGet(f.h, loginToken, cookie)
		p := decodeProblem(t, rec, http.StatusUnauthorized)
		if p.Detail != usedLinkDetail {
			t.Errorf("cookie %q: detail %q", cookie, p.Detail)
		}
		if rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("cookie %q: set a cookie", cookie)
		}
		if strings.Contains(rec.Body.String(), loginToken) || strings.Contains(rec.Body.String(), f.session) {
			t.Errorf("cookie %q: body echoes a secret: %q", cookie, rec.Body)
		}
	}
}

// TestAuth_SecondUseWithSessionCookie303: reloading the link in the browser
// that already logged in just goes to the UI.
func TestAuth_SecondUseWithSessionCookie303(t *testing.T) {
	f := newFixture(t)
	rec := authGet(f.h, loginToken, f.session)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("status %d Location %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("minted another session: %q", rec.Header().Get("Set-Cookie"))
	}
}

func TestAuth_ConcurrentExchangesOneWins(t *testing.T) {
	f := newFixture(t)
	h := NewServer(f.app, f.cfg)
	const n = 32
	recs := make([]*httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			recs[i] = authGet(h, loginToken, "")
		}()
	}
	close(start)
	wg.Wait()
	won := 0
	for _, rec := range recs {
		switch {
		case rec.Code == http.StatusSeeOther && rec.Header().Get("Set-Cookie") != "":
			won++
		case rec.Code == http.StatusUnauthorized && rec.Header().Get("Set-Cookie") == "":
		default:
			t.Errorf("unexpected answer %d %v", rec.Code, rec.Header())
		}
	}
	if won != 1 {
		t.Fatalf("%d exchanges got a session, want exactly 1", won)
	}
}

func TestAuth_BadToken401(t *testing.T) {
	f := newFixture(t)
	fresh := NewServer(f.app, f.cfg)
	for _, h := range []http.Handler{fresh, f.h} { // before and after the link is used
		for _, target := range []string{
			"/auth",
			"/auth?token=",
			"/auth?token=guess-value",
			"/auth?token=" + loginToken + "x",
			"/auth?token=" + loginToken[:len(loginToken)-1],
		} {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.Host = testHost
			rec := serve(h, req)
			p := decodeProblem(t, rec, http.StatusUnauthorized)
			if p.Type != "urn:artio:problem:unauthorized" || p.Detail != "invalid or missing token" {
				t.Errorf("%s: %+v", target, p)
			}
			if sc := rec.Header().Get("Set-Cookie"); sc != "" {
				t.Errorf("%s: set a cookie %q", target, sc)
			}
			if strings.Contains(rec.Body.String(), "guess-value") || strings.Contains(rec.Body.String(), loginToken[:8]) {
				t.Errorf("%s: body echoes a token: %q", target, rec.Body)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("%s: Cache-Control %q", target, cc)
			}
		}
	}
	// The fresh server's link is still unused after all those attempts.
	login(t, fresh, loginToken)
}

// TestAuth_DeadLinkInBrowser303: a person who opens a used or wrong link gets
// the UI, which explains how to sign in, not a page of JSON. It grants nothing.
func TestAuth_DeadLinkInBrowser303(t *testing.T) {
	const chromeAccept = "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8"
	f := newFixture(t) // already logged in once
	for name, target := range map[string]string{
		"used":    "/auth?token=" + loginToken,
		"wrong":   "/auth?token=guess-value",
		"missing": "/auth",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = testHost
		req.Header.Set("Accept", chromeAccept)
		rec := serve(f.h, req)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Errorf("%s: status %d Location %q, want 303 to /", name, rec.Code, rec.Header().Get("Location"))
		}
		if sc := rec.Header().Get("Set-Cookie"); sc != "" {
			t.Errorf("%s: set a cookie %q", name, sc)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control %q", name, cc)
		}
		if body := rec.Body.String(); strings.Contains(body, loginToken) || strings.Contains(body, "guess-value") {
			t.Errorf("%s: body echoes a token: %q", name, body)
		}
	}
}

// TestAuth_DeadLinkElsewhere401: anything that does not ask for a page, such
// as curl (Accept: */*), keeps the problem response.
func TestAuth_DeadLinkElsewhere401(t *testing.T) {
	f := newFixture(t)
	for _, accept := range []string{"*/*", "application/json", "application/problem+json"} {
		req := httptest.NewRequest(http.MethodGet, "/auth?token="+loginToken, nil)
		req.Host = testHost
		req.Header.Set("Accept", accept)
		if p := decodeProblem(t, serve(f.h, req), http.StatusUnauthorized); p.Detail != usedLinkDetail {
			t.Errorf("%s: detail %q", accept, p.Detail)
		}
	}
}

// TestAuth_OnlyGET: only a browser's GET may spend the link.
func TestAuth_OnlyGET(t *testing.T) {
	f := newFixture(t)
	h := NewServer(f.app, f.cfg)
	req := httptest.NewRequest(http.MethodPost, "/auth?token="+loginToken, nil)
	req.Host = testHost
	decodeProblem(t, serve(h, req), http.StatusForbidden) // no Origin

	for _, method := range []string{http.MethodPost, http.MethodHead} {
		req = httptest.NewRequest(method, "/auth?token="+loginToken, nil)
		req.Host = testHost
		req.Header.Set("Origin", testOrigin)
		rec := serve(h, req)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Allow") != "GET" {
			t.Fatalf("%s: status %d headers %v", method, rec.Code, rec.Header())
		}
	}
	login(t, h, loginToken) // still unused
}

func TestAPI_NoCookie401(t *testing.T) {
	f := newFixture(t)
	for name, cookie := range map[string]string{
		"none":          "",
		"empty":         testCookie + "=",
		"wrong":         testCookie + "=" + f.session[:len(f.session)-1] + "x",
		"prefix":        testCookie + "=" + f.session[:5],
		"login token":   testCookie + "=" + loginToken,
		"other cookie":  "session=" + f.session,
		"session+extra": testCookie + "=" + f.session + "x",
		"no port":       "artio_session=" + f.session,
		"other port":    "artio_session_7778=" + f.session,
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

// TestAPI_LoginTokenIsNotASession: the token only buys a session at /auth;
// as a cookie it opens nothing, before or after the exchange.
func TestAPI_LoginTokenIsNotASession(t *testing.T) {
	f := newFixture(t)
	fresh := NewServer(f.app, f.cfg)
	for _, h := range []http.Handler{fresh, f.h} {
		decodeProblem(t, serve(h, authed(loginToken, http.MethodGet, "/api/v1/tools", "")), http.StatusUnauthorized)
	}
	// The session the exchange issued does open the API.
	var tools []any
	decodeJSON(t, serve(f.h, authed(f.session, http.MethodGet, "/api/v1/tools", "")), &tools)
}

func TestAPI_NoSessionBeforeLogin(t *testing.T) {
	f := newFixture(t)
	fresh := NewServer(f.app, f.cfg)
	decodeProblem(t, serve(fresh, authed(f.session, http.MethodGet, "/api/v1/tools", "")), http.StatusUnauthorized)
}

func TestHost_Foreign403(t *testing.T) {
	f := newFixture(t)
	for _, host := range []string{"evil.com:7777", "evil.com", "127.0.0.1", "127.0.0.1:7778", "localhost:5173", "[::1]:7777", "127.0.0.1.evil.com:7777", ""} {
		for _, target := range []string{"/api/v1/tools", "/auth?token=" + loginToken, "/", "/tools/omp/plugins"} {
			req := f.request(http.MethodGet, target, "")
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
		req := f.request(http.MethodGet, "/api/v1/tools", "")
		req.Host = host
		if rec := serve(f.h, req); rec.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", host, rec.Code, rec.Body)
		}
	}
}

func TestOrigin_ForeignPost403(t *testing.T) {
	f := newFixture(t)
	for _, origin := range []string{"http://evil.com", "null", "http://127.0.0.1:7778", "https://127.0.0.1:7777", "http://localhost:5173", "http://127.0.0.1:7777/"} {
		req := f.request(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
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
		req := f.request(method, "/api/v1/tools/pi/mcp-servers/gh", `{"name":"gh","transport":"stdio","command":"x"}`)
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
		req := f.request(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
		req.Header.Set("Origin", origin)
		if rec := serve(f.h, req); rec.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", origin, rec.Code, rec.Body)
		}
	}
}

// TestSecurity_Order checks hostCheck → cookieAuth → originCheck on /api.
func TestSecurity_Order(t *testing.T) {
	f := newFixture(t)
	req := f.request(http.MethodPost, "/api/v1/updates/check", "")
	req.Host = "evil.com:7777"
	req.Header.Del("Cookie")
	req.Header.Set("Origin", "http://evil.com")
	decodeProblem(t, serve(f.h, req), http.StatusForbidden) // host first

	req = f.request(http.MethodPost, "/api/v1/updates/check", "")
	req.Header.Del("Cookie")
	req.Header.Set("Origin", "http://evil.com")
	decodeProblem(t, serve(f.h, req), http.StatusUnauthorized) // then the cookie

	req = f.request(http.MethodPost, "/api/v1/updates/check", "")
	req.Header.Set("Origin", "http://evil.com")
	decodeProblem(t, serve(f.h, req), http.StatusForbidden) // then the origin
}

func TestSecurity_EmptyServerTokenAcceptsNothing(t *testing.T) {
	f := newFixture(t)
	h := NewServer(f.app, Config{Port: testPort, Token: "", DistFS: f.dist})

	req := httptest.NewRequest(http.MethodGet, "/auth?token=", nil)
	req.Host = testHost
	decodeProblem(t, serve(h, req), http.StatusUnauthorized)

	req = f.request(http.MethodGet, "/api/v1/tools", "")
	req.Header.Set("Cookie", testCookie+"=")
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

// unknownLength gives req a body of unknown length, as a chunked request
// has on the wire.
func unknownLength(req *http.Request, body string) *http.Request {
	req.Body = io.NopCloser(strings.NewReader(body))
	req.ContentLength = -1
	return req
}

// TestAPI_BodyMustBeJSON: a request body is accepted only as
// application/json, so no form or text/plain post (which a page may send
// without a CORS preflight) ever reaches a service.
func TestAPI_BodyMustBeJSON(t *testing.T) {
	const target = "/api/v1/tools/pi/mcp-servers"
	const body = `{"name":"new","transport":"stdio","command":"npx"}`
	f := newFixture(t)
	for name, ct := range map[string]string{
		"text/plain":        "text/plain",
		"text/plain json":   "text/plain; charset=utf-8",
		"none":              "",
		"form":              "application/x-www-form-urlencoded",
		"multipart":         "multipart/form-data; boundary=x",
		"lookalike":         "application/jsonp",
		"problem+json":      "application/problem+json",
		"malformed params":  "application/json; charset",
		"malformed doubled": "application/json;;",
	} {
		for _, chunked := range []bool{false, true} {
			req := f.request(http.MethodPost, target, body)
			if chunked {
				unknownLength(req, body)
			}
			req.Header.Del("Content-Type")
			if ct != "" {
				req.Header.Set("Content-Type", ct)
			}
			rec := serve(f.h, req)
			p := decodeProblem(t, rec, http.StatusUnsupportedMediaType)
			if p.Type != "urn:artio:problem:unsupported-media-type" || p.Detail != "a request body must be application/json" {
				t.Errorf("%s (chunked %v): %+v", name, chunked, p)
			}
		}
	}
	if calls := f.mcp.CallLog(); len(calls) != 0 {
		t.Fatalf("a non-JSON body reached the service: %q", calls)
	}

	// application/json with parameters, in any case, is JSON.
	for _, ct := range []string{"application/json; charset=utf-8", "Application/JSON"} {
		req := f.request(http.MethodPost, target, strings.Replace(body, "new", "n"+strconv.Itoa(len(ct)), 1))
		req.Header.Set("Content-Type", ct)
		if rec := serve(f.h, req); rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", ct, rec.Code, rec.Body)
		}
	}
}

// TestAPI_BodylessPostNeedsNoContentType: action endpoints take no body
// and so need no Content-Type.
func TestAPI_BodylessPostNeedsNoContentType(t *testing.T) {
	f := newFixture(t)
	for _, chunked := range []bool{false, true} {
		req := f.request(http.MethodPost, "/api/v1/tools/pi/plugins/p1@m1/enable", "")
		if chunked {
			unknownLength(req, "")
		}
		req.Header.Del("Content-Type")
		if rec := serve(f.h, req); rec.Code != http.StatusOK {
			t.Fatalf("chunked %v: status %d: %s", chunked, rec.Code, rec.Body)
		}
	}
}

// TestAPI_BodyTooLarge413: request bodies are capped at 1 MiB; a larger one
// is refused with 413, whether its length is declared or not.
func TestAPI_BodyTooLarge413(t *testing.T) {
	const target = "/api/v1/tools/pi/mcp-servers"
	f := newFixture(t)
	withCommandLen := func(name string, n int) string {
		return `{"name":"` + name + `","transport":"stdio","command":"` + strings.Repeat("x", n) + `"}`
	}
	overhead := len(withCommandLen("big", 0))

	big := withCommandLen("big", 1<<20-overhead+1) // 1 MiB + 1 byte
	for _, chunked := range []bool{false, true} {
		req := f.request(http.MethodPost, target, big)
		if chunked {
			unknownLength(req, big)
		}
		rec := serve(f.h, req)
		p := decodeProblem(t, rec, http.StatusRequestEntityTooLarge)
		if p.Type != "urn:artio:problem:request-too-large" || p.Detail != "the request body is larger than 1 MiB" {
			t.Errorf("chunked %v: %+v", chunked, p)
		}
	}
	if calls := f.mcp.CallLog(); len(calls) != 0 {
		t.Fatalf("an oversized body reached the service: %q", calls)
	}

	// Exactly 1 MiB is allowed.
	limit := withCommandLen("max", 1<<20-overhead)
	if len(limit) != 1<<20 {
		t.Fatalf("test body is %d bytes", len(limit))
	}
	if rec := serve(f.h, unknownLength(f.request(http.MethodPost, target, limit), limit)); rec.Code != http.StatusOK {
		t.Fatalf("1 MiB body: status %d: %.200s", rec.Code, rec.Body)
	}
}
