package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// placeholderPage stands in for index.html while the web UI is not built:
// a plain checkout embeds a web/dist that holds only .gitkeep.
const placeholderPage = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>artio</title></head>
<body><p>UI not built — run make web</p></body>
</html>
`

// contentSecurityPolicy limits the UI to its own scripts, styles, images
// and API, so injected markup cannot load or send anything elsewhere.
// 'unsafe-inline' for styles is deliberate: shadcn/ui and Radix position
// popovers and menus with inline style attributes. Scripts get no such
// exception.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; " +
	"frame-ancestors 'none'; form-action 'self'"

// spaHandler serves the built web UI from dist: existing files as they are,
// and index.html for every other path so the client-side router can handle
// it. Missing assets are 404s rather than index.html: anything under
// /assets/ (Vite's output directory) and root-level files such as
// /favicon.ico. Deeper paths are client routes, whose ids may hold dots
// (npm:@foo/pi-tools@1.0.0, a.b). Nothing under /api is ever served here.
func spaHandler(dist fs.FS) http.Handler {
	index := []byte(placeholderPage)
	if dist != nil {
		if b, err := fs.ReadFile(dist, "index.html"); err == nil {
			index = b
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Every UI response, index.html and the placeholder included.
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeProblem(w, kindMethodNotAllowed, "the UI is read-only; use GET")
			return
		}
		p := path.Clean("/" + r.URL.Path)
		// The mux routes /api and /api/ to the API. A path that only decodes
		// to /api/... (as /api%2Fv1/tools does) lands here, and still must
		// not get the UI.
		if p == "/api" || strings.HasPrefix(p, "/api/") {
			writeProblem(w, kindNotFound, "no such API route")
			return
		}
		name := strings.TrimPrefix(p, "/")
		if name == "" || name == "index.html" {
			serveIndex(w, index)
			return
		}
		// name is cleaned and rooted, so it holds no "..", and an fs.FS
		// refuses any name that is not fs.ValidPath anyway.
		if dist != nil && fs.ValidPath(name) {
			if fi, err := fs.Stat(dist, name); err == nil && !fi.IsDir() {
				http.ServeFileFS(w, r, dist, name) //nolint:gosec // G703: name is a valid fs.FS path, see above
				return
			}
		}
		if isAssetPath(name) {
			writeProblem(w, kindNotFound, "no such file")
			return
		}
		serveIndex(w, index)
	})
}

// isAssetPath reports whether a missing file (name is the cleaned path
// without its leading slash) is a file request, answered with 404, rather
// than a client route, answered with index.html.
func isAssetPath(name string) bool {
	if name == "assets" || strings.HasPrefix(name, "assets/") {
		return true
	}
	return !strings.Contains(name, "/") && strings.Contains(name, ".")
}

// serveIndex writes the UI entry page. It must be revalidated, so that a
// rebuilt UI loads its new hashed assets.
func serveIndex(w http.ResponseWriter, page []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	_, _ = w.Write(page)
}
