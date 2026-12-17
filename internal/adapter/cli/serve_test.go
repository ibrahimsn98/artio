package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// serveSpy records what reached Deps.Serve.
type serveSpy struct {
	calls []ServeRequest
	ctx   context.Context
	err   error
}

func (s *serveSpy) serve(ctx context.Context, r ServeRequest) error {
	s.calls = append(s.calls, r)
	s.ctx = ctx
	return s.err
}

func TestServeCmd_FlagsReachServe(t *testing.T) {
	h := newHarness(t)
	spy := &serveSpy{}
	h.d.Serve = spy.serve
	if err := h.run("serve", "--port", "9001", "--no-open", "--dev"); err != nil {
		t.Fatal(err)
	}
	if len(spy.calls) != 1 || spy.calls[0] != (ServeRequest{Port: 9001, NoOpen: true, Dev: true}) {
		t.Fatalf("calls %+v", spy.calls)
	}
	if spy.ctx == nil {
		t.Fatal("no context")
	}
	if calls := h.settings.CallLog(); len(calls) != 0 {
		t.Fatalf("read settings despite --port: %q", calls)
	}
}

func TestServeCmd_PortResolution(t *testing.T) {
	for _, tt := range []struct {
		name         string
		settingsPort int
		want         int
	}{
		{"settings", 8123, 8123},
		{"default", 0, domain.DefaultPort},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.settings.Settings.Port = tt.settingsPort
			spy := &serveSpy{}
			h.d.Serve = spy.serve
			if err := h.run("serve"); err != nil {
				t.Fatal(err)
			}
			if len(spy.calls) != 1 || spy.calls[0] != (ServeRequest{Port: tt.want}) {
				t.Fatalf("calls %+v, want port %d", spy.calls, tt.want)
			}
		})
	}
}

func TestServeCmd_SettingsErrorStops(t *testing.T) {
	h := newHarness(t)
	h.settings.Err = map[string]error{"Load": errors.New("parse config.json: bad")}
	spy := &serveSpy{}
	h.d.Serve = spy.serve
	if err := h.run("serve"); err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("err = %v", err)
	}
	if len(spy.calls) != 0 {
		t.Fatalf("served: %+v", spy.calls)
	}
}

func TestServeCmd_BadPortExit2(t *testing.T) {
	for _, port := range []string{"0", "-1", "65536", "x"} {
		h := newHarness(t)
		spy := &serveSpy{}
		h.d.Serve = spy.serve
		if got := ExitCode(h.run("serve", "--port", port)); got != 2 {
			t.Errorf("--port %s: exit %d, want 2", port, got)
		}
		if len(spy.calls) != 0 {
			t.Errorf("--port %s: served", port)
		}
	}
}

func TestServeCmd_ServeErrorReturned(t *testing.T) {
	h := newHarness(t)
	h.d.Serve = (&serveSpy{err: errors.New("ports busy")}).serve
	if err := h.run("serve", "--port", "9001"); err == nil || err.Error() != "ports busy" {
		t.Fatalf("err = %v", err)
	}
}

func TestServeCmd_NilServeFails(t *testing.T) {
	h := newHarness(t)
	if err := h.run("serve", "--port", "9001"); err == nil {
		t.Fatal("no error without Deps.Serve")
	}
}

func TestServeCmd_NoArgs(t *testing.T) {
	h := newHarness(t)
	h.d.Serve = (&serveSpy{}).serve
	if got := ExitCode(h.run("serve", "extra")); got != 2 {
		t.Fatalf("exit %d", got)
	}
}

// TestServeCmd_HelpExplainsOneTimeURL: the help says the login URL works
// once and how to keep it off the process list on a shared machine.
func TestServeCmd_HelpExplainsOneTimeURL(t *testing.T) {
	h := newHarness(t)
	h.d.Serve = (&serveSpy{}).serve
	if err := h.run("serve", "--help"); err != nil {
		t.Fatal(err)
	}
	help := strings.Join(strings.Fields(h.out.String()), " ")
	for _, want := range []string{
		"one-time login URL",
		"restart artio serve for a new one",
		"on shared machines use --no-open and paste the URL yourself",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, h.out)
		}
	}
}
