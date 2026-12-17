// Package httpapi is artio's HTTP driving adapter: the REST API of
// api/openapi.yaml over the application services, the local security that
// keeps other websites from driving it, the embedded web UI, and Serve,
// which runs it all on 127.0.0.1.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/domain"
)

const (
	// apiBase is where the REST API is mounted.
	apiBase = "/api/v1"
	// portFallback is how many ports after the requested one Serve tries.
	portFallback = 20
	// drainTimeout bounds the graceful shutdown.
	drainTimeout = 5 * time.Second
)

// Config configures NewServer.
type Config struct {
	// Port is the port the server is bound to; the Host and Origin
	// allowlists are built from it.
	Port int
	// Token is the single-use login token of the printed URL. /auth trades
	// it, once, for a separate random session cookie.
	Token string
	// DevToken is the single-use login token of the dev URL. Only a dev
	// build with Dev set accepts it.
	DevToken string
	// DistFS holds the built web UI, with index.html at its root.
	DistFS fs.FS
	// Dev adds the Vite dev server to the allowlists. Release builds ignore it.
	Dev bool
	// Home is the home directory artio runs with (--home, else the
	// user's); GET /tools abbreviates it to ~ in displayDir.
	Home string
}

// NewServer returns the server's handler: /auth, the REST API under
// /api/v1, the web UI everywhere else, and the security checks in front of
// them (see security.go): hostCheck on every route, then cookieAuth on
// /api, then originCheck, then jsonBody on /api.
func NewServer(a *app.App, cfg Config) http.Handler {
	g := newGuard(cfg)
	api := noStore(g.cookieAuth(g.originCheck(jsonBody(apiHandler(a, cfg.Home)))))
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.Handle("/api", api)
	mux.Handle("/auth", noStore(g.originCheck(http.HandlerFunc(g.auth))))
	mux.Handle("/", g.originCheck(spaHandler(cfg.DistFS)))
	return baseHeaders(g.hostCheck(mux))
}

// apiHandler wires the strict handlers into the generated std-http router,
// with every generated error path answering with a problem.
func apiHandler(a *app.App, home string) http.Handler {
	strict := apidto.NewStrictHandlerWithOptions(&handlers{app: a, home: home},
		[]apidto.StrictMiddlewareFunc{strictReveal},
		apidto.StrictHTTPServerOptions{
			// A body that does not decode.
			RequestErrorHandlerFunc: badRequest,
			// An error a handler returned, or a failure writing its response.
			ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) { problem(w, err) },
		})
	mux := http.NewServeMux()
	apidto.HandlerWithOptions(strict, apidto.StdHTTPServerOptions{
		BaseURL:    apiBase,
		BaseRouter: mux,
		// A parameter that does not bind, such as reveal=maybe.
		ErrorHandlerFunc: badRequest,
	})
	return routeOrProblem(mux)
}

// ServeOptions configures Serve.
type ServeOptions struct {
	// Port is the first port to try; when it is busy the next 20 are tried.
	Port int
	// NoOpen skips opening the browser.
	NoOpen bool
	// Dev trusts the Vite dev server too; only dev builds accept it.
	Dev bool
	// DistFS holds the built web UI, with index.html at its root.
	DistFS fs.FS
	// Home is the home directory artio runs with (see Config.Home).
	Home string
	// Out receives the "artio UI: <url>" line. It is the only place a
	// login token is ever shown, and no session id is shown at all: artio
	// logs no request.
	Out io.Writer
	// Open opens a URL in a browser. Nil means the platform opener: open on
	// macOS, xdg-open on Linux. Tests inject one that launches nothing.
	Open func(url string) error
}

// Serve runs the UI and the API on 127.0.0.1 until ctx is cancelled, then
// lets in-flight requests finish for up to 5s before closing them. New
// single-use login tokens are minted for every run and never stored.
func Serve(ctx context.Context, a *app.App, o ServeOptions) error {
	if o.Dev && !devAllowed {
		return fmt.Errorf("%w: dev mode requires a dev build", domain.ErrInvalidArgument)
	}
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	token, err := NewToken()
	if err != nil {
		return err
	}
	var devToken string
	if devAllowed && o.Dev {
		// The dev URL gets its own single-use token, so opening one link
		// does not spend the other.
		if devToken, err = NewToken(); err != nil {
			return err
		}
	}
	ln, err := listen(o.Port)
	if err != nil {
		return err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{
		Handler:           NewServer(a, Config{Port: port, Token: token, DevToken: devToken, DistFS: o.DistFS, Dev: o.Dev, Home: o.Home}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: a mutation answers only when its tool commands
		// end, and the services bound those by the configurable command
		// timeout (2m by default; an MCP edit may run two commands). A
		// server-wide write deadline would cut off a slow "claude plugin
		// update" in mid-response.
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	authURL := fmt.Sprintf("http://127.0.0.1:%d/auth?token=%s", port, token)
	_, _ = fmt.Fprintf(out, "artio UI: %s\n", authURL)
	openURL := authURL
	if devAllowed && o.Dev {
		// The dev UI is served by Vite and its cookie must be set there.
		openURL = fmt.Sprintf("http://%s/auth?token=%s", viteDevHost, devToken)
		_, _ = fmt.Fprintf(out, "artio dev UI: %s\n", openURL)
	}
	if !o.NoOpen {
		open := o.Open
		if open == nil {
			open = openBrowser
		}
		if err := open(openURL); err != nil {
			_, _ = fmt.Fprintf(out, "artio: could not open a browser (%v); open the URL above\n", err)
		}
	}

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	drainCtx, cancel := context.WithTimeout(context.Background(), drainTimeout)
	defer cancel()
	if err := srv.Shutdown(drainCtx); err != nil {
		// Requests still running after the drain are cut off.
		_ = srv.Close()
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// listen binds 127.0.0.1 (never another interface) on port, or on the first
// free one of the next portFallback ports. Only "address in use" moves on
// to the next port; any other failure is returned at once.
func listen(port int) (net.Listener, error) {
	var busy error
	for p := port; p <= port+portFallback; p++ {
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
		if err == nil {
			return ln, nil
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return nil, fmt.Errorf("listen on 127.0.0.1:%d: %w", p, err)
		}
		busy = err
	}
	return nil, fmt.Errorf("ports %d to %d on 127.0.0.1 are all in use: %w", port, port+portFallback, busy)
}

// openBrowser opens url with the platform's opener without waiting for the
// browser.
func openBrowser(url string) error {
	var name string
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "linux":
		name = "xdg-open"
	default:
		return fmt.Errorf("no browser opener on %s", runtime.GOOS)
	}
	cmd := exec.Command(name, url) //nolint:gosec // G204: a fixed opener; Serve built the URL
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
