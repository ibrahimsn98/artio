package httpapi

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"

	"github.com/ibrahimsn98/artio/internal/domain"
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
// Behind them jsonBody accepts API bodies only as application/json and of
// at most 1 MiB, and the UI carries a Content-Security-Policy (spa.go).
//
// No response sets CORS headers, so other origins cannot read responses.

const (
	// sessionCookiePrefix starts the session cookie's name, which ends in
	// the server's port (see sessionCookieName).
	sessionCookiePrefix = "artio_session_"
	tokenBytes          = 32
	// viteDevHost is the Vite dev server, trusted only in dev builds.
	viteDevHost = "localhost:5173"
	// msgLinkUsed answers a login link that was already traded for a
	// session, to a browser that does not hold that session.
	msgLinkUsed = "this login link was already used; restart artio serve for a new one"
)

// sessionCookieName names the session cookie of the server on port.
// Browsers scope cookies by host, not port, so every artio server on
// 127.0.0.1 shares one jar: a fixed name would let logging in to a second
// server (a second `artio serve`, or the next port when the first is busy)
// overwrite the first server's session and log the browser out of it.
func sessionCookieName(port int) string {
	return fmt.Sprintf("%s%d", sessionCookiePrefix, port)
}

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
	cookie  string // the session cookie's name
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
	g := &guard{hosts: map[string]bool{}, origins: map[string]bool{}, cookie: sessionCookieName(cfg.Port)}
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
	c, err := r.Cookie(g.cookie)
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
// session and refuse any other (refuseLogin), so a leaked link (shell
// history, a shared screen) is worthless once used. No answer repeats the
// token or the session id. HEAD is refused so a link checker cannot spend
// the link.
func (g *guard) auth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeProblem(w, kindMethodNotAllowed, "use GET")
		return
	}
	l := g.matchLogin(r.URL.Query().Get("token"))
	if l == nil {
		refuseLogin(w, r, "invalid or missing token")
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
		refuseLogin(w, r, msgLinkUsed)
		return
	}
	// No Secure attribute: the server speaks plain HTTP on loopback, and a
	// browser never sends a Secure cookie over http, so it would lock the UI
	// out. HttpOnly keeps it from scripts; SameSite=Strict from other sites.
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: no Secure on loopback http, see above
		Name:     g.cookie,
		Value:    session,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// refuseLogin answers a link that opens nothing. A browser goes to the UI,
// whose first API call fails without a session, so it shows how to sign in.
// Everything else gets the 401 problem. Neither grants a session.
func refuseLogin(w http.ResponseWriter, r *http.Request, detail string) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	writeProblem(w, kindUnauthorized, detail)
}

const (
	// maxBodyBytes caps an API request body. The largest real body, an MCP
	// server with its env and headers, is a few KiB.
	maxBodyBytes = 1 << 20
	msgTooLarge  = "the request body is larger than 1 MiB"
)

// jsonBody guards API request bodies. A body larger than maxBodyBytes is
// refused with 413, at once when its length is declared and as soon as the
// handler reads past the cap when it is not (chunked). A request with a
// body must declare it application/json (parameters such as charset are
// fine) or gets 415: form and text/plain posts are what a page on another
// site can send without a CORS preflight, so refusing them backs up the
// Origin check. Bodyless requests, such as POST .../enable, need no
// Content-Type.
func jsonBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxBodyBytes {
			writeProblem(w, kindTooLarge, msgTooLarge)
			return
		}
		if r.Body == nil {
			r.Body = http.NoBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		has, err := hasBody(r)
		if err != nil {
			problem(w, fmt.Errorf("%w: read request body: %w", domain.ErrInvalidArgument, err))
			return
		}
		if has {
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				writeProblem(w, kindUnsupportedMedia, "a request body must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// hasBody reports whether r has a non-empty body. A body of unknown length
// is peeked at for one byte, which is put back.
func hasBody(r *http.Request) (bool, error) {
	if r.ContentLength >= 0 {
		return r.ContentLength > 0, nil
	}
	var b [1]byte
	n, err := io.ReadFull(r.Body, b[:])
	if n == 0 {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	r.Body = readCloser{io.MultiReader(bytes.NewReader(b[:n]), r.Body), r.Body}
	return true, nil
}

// readCloser reads from Reader and closes Closer.
type readCloser struct {
	io.Reader
	io.Closer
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
