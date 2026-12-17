package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
)

// The local server can run tool commands (an MCP entry is a command line),
// so a page on any other site that could drive it would be remote code
// execution. Three checks stop that, in this order:
//
//   - hostCheck, on every route: the Host header must name this server,
//     which defeats DNS rebinding (evil.com resolving to 127.0.0.1).
//   - cookieAuth, on /api: the request must carry the per-launch session
//     cookie, which only the /auth?token= URL printed by Serve sets. It is
//     SameSite=Strict, so other sites' requests never carry it.
//   - originCheck, on every unsafe method: Origin must be this server, so
//     no cross-site form or fetch can change anything even with the cookie.
//
// No response sets CORS headers, so other origins cannot read responses.

const (
	sessionCookie = "artio_session"
	tokenBytes    = 32
	// viteDevHost is the Vite dev server, trusted only in dev builds.
	viteDevHost = "localhost:5173"
)

// NewToken returns a new session token: 32 random bytes, base64url without
// padding, so it is safe in a query string and a cookie value.
func NewToken() (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// guard holds one launch's token and allowlists.
type guard struct {
	token   string
	hosts   map[string]bool
	origins map[string]bool
}

func newGuard(cfg Config) *guard {
	hosts := []string{fmt.Sprintf("127.0.0.1:%d", cfg.Port), fmt.Sprintf("localhost:%d", cfg.Port)}
	if devAllowed && cfg.Dev {
		hosts = append(hosts, viteDevHost)
	}
	g := &guard{token: cfg.Token, hosts: map[string]bool{}, origins: map[string]bool{}}
	for _, h := range hosts {
		g.hosts[h] = true
		g.origins["http://"+h] = true
	}
	return g
}

// validToken compares v with the launch token in constant time. An empty
// launch token matches nothing, so a misconfigured server is locked, not open.
func (g *guard) validToken(v string) bool {
	return g.token != "" && subtle.ConstantTimeCompare([]byte(v), []byte(g.token)) == 1
}

func (g *guard) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.hosts[strings.ToLower(r.Host)] {
			writeProblem(w, kindForbidden, "this Host is not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *guard) cookieAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || !g.validToken(c.Value) {
			writeProblem(w, kindUnauthorized, "no valid session: open the URL that artio serve printed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *guard) originCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !g.origins[r.Header.Get("Origin")] {
			writeProblem(w, kindForbidden, "cross-origin or origin-less request refused")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// auth serves GET /auth?token=T: a valid T sets the session cookie and
// redirects to the UI. Neither answer repeats the token it was given.
func (g *guard) auth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeProblem(w, kindMethodNotAllowed, "use GET")
		return
	}
	if !g.validToken(r.URL.Query().Get("token")) {
		writeProblem(w, kindUnauthorized, "invalid or missing token")
		return
	}
	// No Secure attribute: the server speaks plain HTTP on loopback, and a
	// browser never sends a Secure cookie over http, so it would lock the UI
	// out. HttpOnly keeps it from scripts; SameSite=Strict from other sites.
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: no Secure on loopback http, see above
		Name:     sessionCookie,
		Value:    g.token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// noStore keeps API and auth responses out of every cache.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// baseHeaders sets the headers every response carries: no MIME sniffing and
// no framing by other sites.
func baseHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
