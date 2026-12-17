package shared

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

func TestResolveBinary_Order(t *testing.T) {
	dir := t.TempDir()
	knownDir := filepath.Join(dir, "known")
	writeFile(t, filepath.Join(knownDir, "notexec"), "#!/bin/sh\n")
	exe := filepath.Join(knownDir, "tool")
	writeFile(t, exe, "#!/bin/sh\n")
	if err := os.Chmod(exe, 0o755); err != nil { //nolint:gosec // G302: test executable
		t.Fatal(err)
	}
	missing := filepath.Join(knownDir, "missing")
	notExec := filepath.Join(knownDir, "notexec")
	known := []string{missing, knownDir, notExec, exe}

	var looked []string
	lookPath := func(onPath map[string]string) func(string) (string, error) {
		return func(name string) (string, error) {
			looked = append(looked, name)
			if p, ok := onPath[name]; ok {
				return p, nil
			}
			return "", errors.New("not found")
		}
	}

	cases := []struct {
		name   string
		binary string
		onPath map[string]string
		want   string
	}{
		{"override wins", "/opt/custom/tool", map[string]string{"tool": "/usr/bin/tool"}, "/opt/custom/tool"},
		{"first name on PATH", "", map[string]string{"tool-beta": "/usr/bin/tool-beta", "tool": "/usr/bin/tool"}, "/usr/bin/tool"},
		{"later name on PATH", "", map[string]string{"tool-beta": "/usr/bin/tool-beta"}, "/usr/bin/tool-beta"},
		{"first existing executable known path", "", nil, exe},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := Options{Binary: tc.binary, LookPath: lookPath(tc.onPath)}
			if got := ResolveBinary(o, []string{"tool", "tool-beta"}, known); got != tc.want {
				t.Fatalf("ResolveBinary = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("nothing found", func(t *testing.T) {
		looked = nil
		o := Options{LookPath: lookPath(nil)}
		if got := ResolveBinary(o, []string{"tool"}, []string{missing}); got != "" {
			t.Fatalf("ResolveBinary = %q, want empty", got)
		}
		if !slices.Equal(looked, []string{"tool"}) {
			t.Fatalf("looked up %v", looked)
		}
	})
}

func TestToolVersion_MemoisedPerBin(t *testing.T) {
	rec := &recorder{reply: func(execx.Cmd) (execx.Result, error) {
		return execx.Result{Stdout: "2.1.348 (Claude Code)\n"}, nil
	}}
	o := Options{Runner: rec}
	bin := filepath.Join(t.TempDir(), "claude")
	parse := func(s string) string { v, _, _ := strings.Cut(s, " "); return v }

	var wg sync.WaitGroup
	got := make([]string, 8)
	for i := range got {
		wg.Go(func() { got[i] = ToolVersion(context.Background(), o, bin, parse) })
	}
	wg.Wait()
	for i, v := range got {
		if v != "2.1.348" {
			t.Fatalf("call %d: version = %q", i, v)
		}
	}
	// A different parser over the memoised output still applies.
	if v := ToolVersion(context.Background(), o, bin, nil); v != "2.1.348 (Claude Code)" {
		t.Fatalf("raw version = %q", v)
	}
	calls := rec.calls()
	if len(calls) != 1 {
		t.Fatalf("ran %d times, want 1", len(calls))
	}
	c := calls[0]
	if c.Path != bin || !slices.Equal(c.Args, []string{"--version"}) || c.Timeout != 5*time.Second || c.Stdin != "" {
		t.Fatalf("cmd = %+v", c)
	}
}

func TestToolVersion_ErrorGivesEmpty(t *testing.T) {
	rec := &recorder{reply: func(execx.Cmd) (execx.Result, error) {
		return execx.Result{Stdout: "1.0.0"}, &execx.ExitError{ExitCode: 1}
	}}
	o := Options{Runner: rec}
	bin := filepath.Join(t.TempDir(), "broken")
	for range 2 {
		if v := ToolVersion(context.Background(), o, bin, nil); v != "" {
			t.Fatalf("version = %q, want empty", v)
		}
	}
	if n := len(rec.calls()); n != 1 {
		t.Fatalf("ran %d times, want the failure memoised too", n)
	}
	if v := ToolVersion(context.Background(), o, "", nil); v != "" {
		t.Fatalf("empty bin: version = %q", v)
	}
}

func TestToolVersion_CancelledContextNotMemoised(t *testing.T) {
	rec := &recorder{reply: func(execx.Cmd) (execx.Result, error) {
		return execx.Result{Stdout: "1.0.0"}, nil
	}}
	o := Options{Runner: rec}
	bin := filepath.Join(t.TempDir(), "tool")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	failing := Options{Runner: runnerFunc(func(ctx context.Context, _ execx.Cmd) (execx.Result, error) {
		return execx.Result{}, ctx.Err()
	})}
	if v := ToolVersion(ctx, failing, bin, nil); v != "" {
		t.Fatalf("cancelled: version = %q", v)
	}
	if v := ToolVersion(context.Background(), o, bin, nil); v != "1.0.0" {
		t.Fatalf("after cancel: version = %q, want a fresh run", v)
	}
}
