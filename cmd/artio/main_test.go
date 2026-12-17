package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestHomeFromArgs(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{nil, "/default"},
		{[]string{"tools"}, "/default"},
		{[]string{"--home", "/a", "tools"}, "/a"},
		{[]string{"tools", "--home=/b"}, "/b"},
		{[]string{"--home"}, "/default"},
		{[]string{"--home", "/a", "--home=/c"}, "/c"},
		{[]string{"--", "--home", "/z"}, "/default"},
	}
	for _, tt := range tests {
		if got := homeFromArgs(tt.args, "/default"); got != tt.want {
			t.Errorf("%v = %q, want %q", tt.args, got, tt.want)
		}
	}
}

func TestToolSet_SkipsDisabled(t *testing.T) {
	st := domain.DefaultSettings()
	st.Tools = map[domain.ToolID]domain.ToolOverride{
		domain.Codex: {Disabled: true},
		domain.Pi:    {ConfigDir: "/x"},
	}
	ids := map[domain.ToolID]bool{}
	adapters, disabled := newToolSet(t.TempDir(), func(string) string { return "" }, t.TempDir())(st)
	for _, a := range adapters {
		ids[a.ID()] = true
	}
	if ids[domain.Codex] || len(ids) != 4 || !ids[domain.Pi] {
		t.Fatalf("ids = %v", ids)
	}
	if len(disabled) != 1 || disabled[0] != domain.Codex {
		t.Fatalf("disabled = %v", disabled)
	}
}

func TestRun_ConfigPathWorksWithCorruptSettings(t *testing.T) {
	home := t.TempDir()
	var out, errb bytes.Buffer
	env := map[string]string{"XDG_CONFIG_HOME": home + "/cfg", "XDG_CACHE_HOME": home + "/cache"}
	write(t, home+"/cfg/artio/config.json", "{not json")
	code := run([]string{"--home", home, "config", "path"}, strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] })
	if code != 0 || strings.TrimSpace(out.String()) != home+"/cfg/artio/config.json" {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
	out.Reset()
	errb.Reset()
	code = run([]string{"--home", home, "config", "get"}, strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] })
	if code == 0 || !strings.HasPrefix(errb.String(), "artio: ") {
		t.Fatalf("config get on corrupt file: code %d err %q", code, errb.String())
	}
}

func TestRun_BadOutputExit2(t *testing.T) {
	home := t.TempDir()
	var out, errb bytes.Buffer
	code := run([]string{"--home", home, "-o", "yaml", "version"}, strings.NewReader(""), &out, &errb, false, func(string) string { return "" })
	if code != 2 || strings.Count(errb.String(), "artio: ") != 1 {
		t.Fatalf("code %d err %q", code, errb.String())
	}
}

// TestRun_InvalidSettingsFailClosed pins I4 end to end: a corrupt settings
// file stops the commands that act on the tools (exit 2) instead of
// silently running them on the defaults.
func TestRun_InvalidSettingsFailClosed(t *testing.T) {
	noToolBinaries(t)
	home := t.TempDir()
	env := map[string]string{"XDG_CONFIG_HOME": home + "/cfg", "XDG_CACHE_HOME": home + "/cache"}
	path := home + "/cfg/artio/config.json"
	write(t, path, "{not json")
	for _, args := range [][]string{{"tools"}, {"mcp", "list", "--tool", "pi"}} {
		var out, errb bytes.Buffer
		code := run(append([]string{"--home", home}, args...), strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] })
		msg := errb.String()
		if code != 2 || out.Len() != 0 {
			t.Fatalf("%v: code %d out %q err %q", args, code, out.String(), msg)
		}
		for _, want := range []string{"artio: settings file is invalid", path, "invalid character", "artio config path"} {
			if !strings.Contains(msg, want) {
				t.Fatalf("%v: stderr %q lacks %q", args, msg, want)
			}
		}
	}
	var out, errb bytes.Buffer
	if code := run([]string{"--home", home, "version"}, strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] }); code != 0 {
		t.Fatalf("version: code %d err %q", code, errb.String())
	}
}

// TestRun_DisabledToolMessage pins I4: a tool turned off in the settings
// says so, keeping the not-found exit code.
func TestRun_DisabledToolMessage(t *testing.T) {
	noToolBinaries(t)
	home := t.TempDir()
	env := map[string]string{"XDG_CONFIG_HOME": home + "/cfg", "XDG_CACHE_HOME": home + "/cache"}
	write(t, home+"/cfg/artio/config.json", `{"version": 1, "tools": {"omp": {"disabled": true}}}`)
	var out, errb bytes.Buffer
	code := run([]string{"--home", home, "mcp", "list", "--tool", "omp"}, strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] })
	want := "artio: tool \"omp\" is disabled in settings (tools.omp.disabled)\n"
	if code != 3 || errb.String() != want {
		t.Fatalf("code %d err %q, want 3 and %q", code, errb.String(), want)
	}
}

// noToolBinaries points PATH at an empty directory, so a test that goes
// through run cannot find, let alone start, a real tool binary.
func noToolBinaries(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

// TestWire_SettingsChangeRebuildsTools pins I7: a settings change made
// through the app (as PUT /settings does on a running server) reaches the
// registry without a restart.
func TestWire_SettingsChangeRebuildsTools(t *testing.T) {
	noToolBinaries(t)
	home := t.TempDir()
	env := map[string]string{"XDG_CONFIG_HOME": home + "/cfg", "XDG_CACHE_HOME": home + "/cache"}
	g := wire(home, func(k string) string { return env[k] })
	if g.settingsErr != nil {
		t.Fatal(g.settingsErr)
	}
	if _, err := g.reg.Get(domain.OMP); err != nil {
		t.Fatalf("omp before: %v", err)
	}
	if err := g.app.Settings.Set(context.Background(), "tools.omp.disabled", "true"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.reg.Get(domain.OMP); err == nil || !strings.Contains(err.Error(), "disabled in settings") {
		t.Fatalf("omp after disabling: err = %v", err)
	}
	if _, err := g.app.MCP.List(context.Background(), domain.OMP, false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("MCP.List(omp) after disabling: err = %v", err)
	}
	for _, a := range g.reg.All() {
		if a.ID() == domain.OMP {
			t.Fatal("All still lists omp")
		}
	}
	if err := g.app.Settings.Set(context.Background(), "tools.omp.disabled", "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.reg.Get(domain.OMP); err != nil {
		t.Fatalf("omp after enabling again: %v", err)
	}
}

// TestRun_ErrorLineSanitised: the "artio: <err>" line goes through the
// CLI's sanitiser, so a message quoting a hostile path (here the settings
// path, through XDG_CONFIG_HOME) cannot drive the terminal.
func TestRun_ErrorLineSanitised(t *testing.T) {
	noToolBinaries(t)
	home := t.TempDir()
	rlo := string(rune(0x202e)) // RIGHT-TO-LEFT OVERRIDE, built at run time: gosec (G116) refuses one in the source
	cfg := home + "/cfg\x1b]0;pwned\x07" + rlo
	env := map[string]string{"XDG_CONFIG_HOME": cfg, "XDG_CACHE_HOME": home + "/cache"}
	write(t, cfg+"/artio/config.json", "{not json")
	var out, errb bytes.Buffer
	code := run([]string{"--home", home, "tools"}, strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] })
	msg := errb.String()
	if code != 2 || !strings.HasPrefix(msg, "artio: ") || !strings.Contains(msg, "/cfg]0;pwned/artio/config.json") {
		t.Fatalf("code %d stderr %q", code, msg)
	}
	if strings.ContainsAny(msg, "\x1b\x07"+rlo) {
		t.Fatalf("control characters reached stderr: %q", msg)
	}
}
