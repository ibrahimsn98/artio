package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// The local server can run tool commands (an MCP entry is a command line),
// so a page on any other site that could drive it would be remote code
// execution. Three checks stop that, in this order:
//
//   - hostCheck, on every route: the Host header must name this server,
//     which defeats DNS rebinding (evil.com resolving to 127.0.0.1).
//   - cookieAuth, on /api: the request must carry a session cookie that
//     /auth issued. /auth trades the token in the URL Serve printed for a
//     fresh random session id, once: the link is single-use, and the token
//     itself never opens the API. The cookie is SameSite=Strict, so other
//     sites' requests never carry it.
//   - originCheck, on every unsafe method: Origin must be this server, so
//     no cross-site form or fetch can change anything even with the cookie.
//
// No response sets CORS headers, so other origins cannot read responses.

const (
	sessionCookie = "artio_session"
	tokenBytes    = 32
	// viteDevHost is the Vite dev server, trusted only in dev builds.
	viteDevHost = "localhost:5173"
	// msgLinkUsed answers a login link that was already traded for a
	// session, to a browser that does not hold that session.
	msgLinkUsed = "this login link was already used; restart artio serve for a new one"
)

// NewToken returns a new random secret, used for login tokens and session
// ids: 32 random bytes, base64url without padding, so it is safe in a query
// string and a cookie value.
func NewToken() (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// loginLink is one single-use login link and the session it was traded for.
type loginLink struct {
	token   string // never changes
	session string // empty until the link is used; guarded by guard.mu
}

// guard holds one launch's login links, sessions and allowlists.
type guard struct {
	hosts   map[string]bool
	origins map[string]bool
	mu      sync.Mutex
	logins  []*loginLink
}

func newGuard(cfg Config) *guard {
	hosts := []string{fmt.Sprintf("127.0.0.1:%d", cfg.Port), fmt.Sprintf("localhost:%d", cfg.Port)}
	tokens := []string{cfg.Token}
	if devAllowed && cfg.Dev {
		hosts = append(hosts, viteDevHost)
		tokens = append(tokens, cfg.DevToken)
	}
	g := &guard{hosts: map[string]bool{}, origins: map[string]bool{}}
	for _, h := range hosts {
		g.hosts[h] = true
		g.origins["http://"+h] = true
	}
	for _, t := range tokens {
		// An empty token is no link, so a misconfigured server is locked,
		// not open.
		if t != "" {
			g.logins = append(g.logins, &loginLink{token: t})
		}
	}
	return g
}

// matchLogin returns the login link whose token is v, or nil. Every token
// is compared in constant time, with no early exit.
func (g *guard) matchLogin(v string) *loginLink {
	var hit *loginLink
	for _, l := range g.logins {
		if subtle.ConstantTimeCompare([]byte(v), []byte(l.token)) == 1 && hit == nil {
			hit = l
		}
	}
	return hit
}

// claim spends l: the first call mints and returns its session id; every
// later call returns "". Concurrent calls get exactly one session.
func (g *guard) claim(l *loginLink) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if l.session != "" {
		return "", nil
	}
	s, err := NewToken()
	if err != nil {
		return "", err // the link stays unused
	}
	l.session = s
	return s, nil
}

// validSession reports whether v is a session id that /auth issued, in
// constant time. Login tokens are never sessions, and an empty v matches
// nothing.
func (g *guard) validSession(v string) bool {
	if v == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	ok := false
	for _, l := range g.logins {
		if l.session != "" && subtle.ConstantTimeCompare([]byte(v), []byte(l.session)) == 1 {
			ok = true
		}
	}
	return ok
}

// hasSession reports whether r carries a valid session cookie.
func (g *guard) hasSession(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	return err == nil && g.validSession(c.Value)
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
		if !g.hasSession(r) {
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

// auth serves GET /auth?token=T. The first request with a valid T trades it
// for a new random session id, set as the session cookie, and redirects to
// the UI. Later requests with T redirect a browser that already holds a
// session and refuse any other, so a leaked link (shell history, a shared
// screen) is worthless once used. No answer repeats the token or the
// session id. HEAD is refused so a link checker cannot spend the link.
func (g *guard) auth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeProblem(w, kindMethodNotAllowed, "use GET")
		return
	}
	l := g.matchLogin(r.URL.Query().Get("token"))
	if l == nil {
		writeProblem(w, kindUnauthorized, "invalid or missing token")
		return
	}
	session, err := g.claim(l)
	if err != nil {
		problem(w, err)
		return
	}
	if session == "" {
		if g.hasSession(r) {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		writeProblem(w, kindUnauthorized, msgLinkUsed)
		return
	}
	// No Secure attribute: the server speaks plain HTTP on loopback, and a
	// browser never sends a Secure cookie over http, so it would lock the UI
	// out. HttpOnly keeps it from scripts; SameSite=Strict from other sites.
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: no Secure on loopback http, see above
		Name:     sessionCookie,
		Value:    session,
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
