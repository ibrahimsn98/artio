package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

var errCorrupt = errors.New("parse settings /cfg/artio/config.json: invalid character 'n'")

// TestSettingsGate pins I4: with a settings file that failed to load, every
// command that would act on the tools refuses (exit 2), naming the file's
// error and how to find it; config, version, help and completion still
// run.
func TestSettingsGate(t *testing.T) {
	refused := [][]string{
		{"tools"},
		{"mcp", "list", "--tool", "pi"},
		{"marketplace", "list", "--tool", "codex"},
		{"plugin", "list", "--tool", "omp"},
		{"skill", "list", "--tool", "claude-code"},
		{"update", "check"},
		{"serve", "--no-open"},
	}
	for _, args := range refused {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			h := newHarness(t, detectedTool(domain.Pi))
			h.d.SettingsErr = errCorrupt
			served := false
			h.d.Serve = func(context.Context, ServeRequest) error { served = true; return nil }
			err := h.run(args...)
			if err == nil || served {
				t.Fatalf("ran: err = %v, served = %v", err, served)
			}
			if ExitCode(err) != exitUsage {
				t.Fatalf("exit %d, want %d (%v)", ExitCode(err), exitUsage, err)
			}
			for _, want := range []string{"settings file is invalid", errCorrupt.Error(), "artio config path"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q lacks %q", err, want)
				}
			}
		})
	}
	allowed := [][]string{
		{"version"},
		{"config", "path"},
		{"help"},
		{"help", "mcp"},
		{"mcp", "--help"},
		{"mcp"},
		{},
		{"completion", "bash"},
		{"__complete", "mcp", ""},
	}
	for _, args := range allowed {
		t.Run("allowed "+strings.Join(args, " "), func(t *testing.T) {
			h := newHarness(t)
			h.d.SettingsErr = errCorrupt
			if err := h.run(args...); err != nil {
				t.Fatalf("err = %v", err)
			}
		})
	}
	// config get and set report the file's own error.
	h := newHarness(t)
	h.d.SettingsErr = errCorrupt
	h.settings.Err = map[string]error{"Load": errCorrupt}
	if err := h.run("config", "get"); !errors.Is(err, errCorrupt) {
		t.Fatalf("config get: err = %v", err)
	}
}
