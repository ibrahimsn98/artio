package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// problemKind is one RFC 9457 problem type: its status, the <kebab> part of
// "urn:artio:problem:<kebab>" and its title, which is the same for every
// occurrence of the type.
type problemKind struct {
	status int
	slug   string
	title  string
}

var (
	kindInvalidArgument  = problemKind{http.StatusBadRequest, "invalid-argument", "Invalid argument"}
	kindUnauthorized     = problemKind{http.StatusUnauthorized, "unauthorized", "Unauthorized"}
	kindForbidden        = problemKind{http.StatusForbidden, "forbidden", "Forbidden"}
	kindReadOnly         = problemKind{http.StatusForbidden, "read-only", "Read-only resource"}
	kindNotFound         = problemKind{http.StatusNotFound, "not-found", "Not found"}
	kindToolNotDetected  = problemKind{http.StatusNotFound, "tool-not-detected", "Tool not detected"}
	kindMethodNotAllowed = problemKind{http.StatusMethodNotAllowed, "method-not-allowed", "Method not allowed"}
	kindConflict         = problemKind{http.StatusConflict, "conflict", "Conflict"}
	kindTooLarge         = problemKind{http.StatusRequestEntityTooLarge, "request-too-large", "Request body too large"}
	kindUnsupportedMedia = problemKind{http.StatusUnsupportedMediaType, "unsupported-media-type", "Unsupported media type"}
	kindBinaryNotFound   = problemKind{http.StatusFailedDependency, "binary-not-found", "Tool binary not found"}
	kindInternal         = problemKind{http.StatusInternalServerError, "internal", "Internal error"}
	kindNotSupported     = problemKind{http.StatusNotImplemented, "not-supported", "Not supported"}
	kindCommandFailed    = problemKind{http.StatusBadGateway, "command-failed", "Tool command failed"}
)

// errorKinds maps the domain sentinels to problem types. The first match
// wins, so an error wrapping two sentinels gets the earlier one.
var errorKinds = []struct {
	err  error
	kind problemKind
}{
	{domain.ErrInvalidArgument, kindInvalidArgument},
	{domain.ErrNotFound, kindNotFound},
	{domain.ErrToolNotDetected, kindToolNotDetected},
	{domain.ErrReadOnly, kindReadOnly},
	{domain.ErrConflict, kindConflict},
	{domain.ErrBinaryNotFound, kindBinaryNotFound},
	{domain.ErrNotSupported, kindNotSupported},
	{domain.ErrCommandFailed, kindCommandFailed},
}

// problem writes err as an application/problem+json response. Every error
// the API produces goes through here or writeProblem: handler errors, the
// generated binders' errors, and the security checks.
func problem(w http.ResponseWriter, err error) {
	// A body that outgrew jsonBody's limit while being decoded. The binder
	// wraps it as a bad request, so it is checked before the sentinels.
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeProblem(w, kindTooLarge, msgTooLarge)
		return
	}
	kind := kindInternal
	for _, k := range errorKinds {
		if errors.Is(err, k.err) {
			kind = k.kind
			break
		}
	}
	writeProblem(w, kind, problemDetail(err))
}

// writeProblem writes one problem response. Problems are never cached.
func writeProblem(w http.ResponseWriter, k problemKind, detail string) {
	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(k.status)
	_ = json.NewEncoder(w).Encode(apidto.Problem{
		Type:   "urn:artio:problem:" + k.slug,
		Title:  k.title,
		Status: k.status,
		Detail: detail,
	})
}

// problemDetail is the human-readable detail for err. For a failed tool
// command it is only the exit code and the stderr tail, which adapters have
// already redacted. Nothing else of the error text is used: the
// CommandError's message starts with its argv, and wrappers may repeat
// argv too (codex's reader wraps with "codex <args>: %w"); argv never
// reaches a response.
func problemDetail(err error) string {
	var ce *domain.CommandError
	if !errors.As(err, &ce) {
		return err.Error()
	}
	detail := fmt.Sprintf("command exited %d", ce.ExitCode)
	if tail := domain.TailOutput(strings.TrimSpace(ce.Stderr)); tail != "" {
		detail += ": " + tail
	}
	return detail
}

// badRequest is the error handler for the generated code's input errors:
// parameters that do not bind and bodies that do not decode.
func badRequest(w http.ResponseWriter, _ *http.Request, err error) {
	problem(w, fmt.Errorf("%w: %w", domain.ErrInvalidArgument, err))
}

// routeOrProblem serves r with mux when one of its patterns matches it, and
// otherwise answers 404 or 405 with a problem instead of ServeMux's
// text/plain pages.
func routeOrProblem(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		var allow []string
		for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete} {
			probe := r.Clone(r.Context())
			probe.Method = m
			if _, pattern := mux.Handler(probe); pattern != "" {
				allow = append(allow, m)
			}
		}
		if len(allow) == 0 {
			writeProblem(w, kindNotFound, "no such API route")
			return
		}
		w.Header().Set("Allow", strings.Join(allow, ", "))
		writeProblem(w, kindMethodNotAllowed, "method "+r.Method+" is not allowed on this route")
	})
}
