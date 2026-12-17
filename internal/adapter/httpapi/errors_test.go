package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestProblem_StatusMapping(t *testing.T) {
	cmdErr := &domain.CommandError{Cmd: []string{"claude", "plugin", "update", "x"}, ExitCode: 2, Stderr: "boom"}
	tests := []struct {
		err    error
		status int
		kind   string
	}{
		{domain.ErrInvalidArgument, 400, "invalid-argument"},
		{domain.ErrNotFound, 404, "not-found"},
		{domain.ErrToolNotDetected, 404, "tool-not-detected"},
		{domain.ErrReadOnly, 403, "read-only"},
		{domain.ErrConflict, 409, "conflict"},
		{domain.ErrBinaryNotFound, 424, "binary-not-found"},
		{domain.ErrNotSupported, 501, "not-supported"},
		{domain.ErrCommandFailed, 502, "command-failed"},
		{cmdErr, 502, "command-failed"},
		{fmt.Errorf("update plugin %q: %w", "x", cmdErr), 502, "command-failed"},
		{fmt.Errorf("skill %q: %w", "s", domain.ErrReadOnly), 403, "read-only"},
		{errors.New("disk on fire"), 500, "internal"},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		problem(rec, tt.err)
		p := decodeProblem(t, rec, tt.status)
		if want := "urn:artio:problem:" + tt.kind; p.Type != want {
			t.Errorf("%v: type %q, want %q", tt.err, p.Type, want)
		}
		if p.Detail == "" {
			t.Errorf("%v: empty detail", tt.err)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%v: Cache-Control %q", tt.err, cc)
		}
	}
}

func TestProblem_TitleIsPerType(t *testing.T) {
	a, b := httptest.NewRecorder(), httptest.NewRecorder()
	problem(a, fmt.Errorf("x: %w", domain.ErrConflict))
	problem(b, fmt.Errorf("y: %w", domain.ErrConflict))
	pa, pb := decodeProblem(t, a, http.StatusConflict), decodeProblem(t, b, http.StatusConflict)
	if pa.Title != pb.Title || pa.Detail == pb.Detail {
		t.Fatalf("titles %q/%q details %q/%q", pa.Title, pb.Title, pa.Detail, pb.Detail)
	}
	if !strings.Contains(pa.Detail, "x: conflict") {
		t.Fatalf("detail %q should carry the error text", pa.Detail)
	}
}

// TestProblem_CommandErrorDetailIsStderrTail: a failed command contributes
// its exit code and stderr tail only; never its argv, whether in the
// CommandError or repeated by a wrapper (codex's reader wraps with
// "codex <args>: %w").
func TestProblem_CommandErrorDetailIsStderrTail(t *testing.T) {
	ce := &domain.CommandError{
		Cmd:      []string{"/usr/bin/codex", "mcp", "add", "gh", "--env", "TOKEN=argv-secret"},
		ExitCode: 3,
		Stderr:   "line one\nfinal line\n",
	}
	for _, err := range []error{
		ce,
		fmt.Errorf("add mcp server %q: %w", "gh", ce),
		fmt.Errorf("codex %s: %w", strings.Join(ce.Cmd[1:], " "), ce),
	} {
		rec := httptest.NewRecorder()
		problem(rec, err)
		p := decodeProblem(t, rec, http.StatusBadGateway)
		if want := "command exited 3: line one\nfinal line"; p.Detail != want {
			t.Fatalf("detail %q, want %q", p.Detail, want)
		}
		for _, leak := range []string{"argv-secret", "TOKEN", "--env", "/usr/bin/codex", "mcp add"} {
			if strings.Contains(rec.Body.String(), leak) {
				t.Fatalf("problem leaked %q: %s", leak, rec.Body)
			}
		}
	}

	// Without stderr.
	rec := httptest.NewRecorder()
	problem(rec, &domain.CommandError{Cmd: []string{"pi", "--secret-flag"}, ExitCode: -1})
	if p := decodeProblem(t, rec, http.StatusBadGateway); p.Detail != "command exited -1" {
		t.Fatalf("detail %q", p.Detail)
	}
}

func TestProblem_LongStderrIsTailed(t *testing.T) {
	long := strings.Repeat("x", 3*domain.MaxOutputBytes) + "END"
	rec := httptest.NewRecorder()
	problem(rec, &domain.CommandError{Cmd: []string{"x"}, ExitCode: 1, Stderr: long})
	p := decodeProblem(t, rec, http.StatusBadGateway)
	if len(p.Detail) > domain.MaxOutputBytes+64 || !strings.HasSuffix(p.Detail, "END") {
		t.Fatalf("detail len %d, suffix %q", len(p.Detail), p.Detail[len(p.Detail)-3:])
	}
}
