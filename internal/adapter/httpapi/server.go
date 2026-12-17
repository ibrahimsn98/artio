// Package httpapi is artio's HTTP driving adapter: the REST API of
// api/openapi.yaml over the application services, the local security that
// keeps other websites from driving it, the embedded web UI, and Serve,
// which runs it all on 127.0.0.1.
package httpapi

import (
	"io/fs"
	"net/http"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app"
)

// apiBase is where the REST API is mounted.
const apiBase = "/api/v1"

// Config configures NewServer.
type Config struct {
	// Port is the port the server is bound to; the Host and Origin
	// allowlists are built from it.
	Port int
	// Token is the per-launch session token.
	Token string
	// DistFS holds the built web UI, with index.html at its root.
	DistFS fs.FS
	// Dev adds the Vite dev server to the allowlists. Release builds ignore it.
	Dev bool
}

// NewServer returns the server's handler: /auth, the REST API under
// /api/v1, the web UI everywhere else, and the security checks in front of
// them (see security.go): hostCheck on every route, then cookieAuth on
// /api, then originCheck.
func NewServer(a *app.App, cfg Config) http.Handler {
	g := newGuard(cfg)
	api := noStore(g.cookieAuth(g.originCheck(apiHandler(a))))
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.Handle("/api", api)
	mux.Handle("/auth", noStore(g.originCheck(http.HandlerFunc(g.auth))))
	mux.Handle("/", g.originCheck(spaHandler(cfg.DistFS)))
	return baseHeaders(g.hostCheck(mux))
}

// apiHandler wires the strict handlers into the generated std-http router,
// with every generated error path answering with a problem.
func apiHandler(a *app.App) http.Handler {
	strict := apidto.NewStrictHandlerWithOptions(&handlers{app: a},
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
