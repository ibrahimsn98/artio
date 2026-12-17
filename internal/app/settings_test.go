package app_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestSettingsService_SetKeys(t *testing.T) {
	e := newEnv(t)
	for key, val := range map[string]string{
		"port":                       "8080",
		"tools.codex.binary":         "/x",
		"tools.codex.config_dir":     "/cfg",
		"tools.claude-code.disabled": "true",
		"update_stale_after":         "1h",
		"command_timeout":            "30s",
	} {
		if err := e.app.Settings.Set(ctx, key, val); err != nil {
			t.Fatalf("Set(%s): %v", key, err)
		}
	}
	got, err := e.app.Settings.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Port != 8080 || got.UpdateStaleAfter != domain.Duration(time.Hour) || got.CommandTimeout != domain.Duration(30*time.Second) {
		t.Fatalf("got %+v", got)
	}
	if o := got.Tools[domain.Codex]; o.Binary != "/x" || o.ConfigDir != "/cfg" {
		t.Fatalf("codex = %+v", o)
	}
	if !got.Tools[domain.ClaudeCode].Disabled {
		t.Fatal("claude-code not disabled")
	}
}

func TestSettingsService_SetRejects(t *testing.T) {
	for _, kv := range [][2]string{
		{"bogus", "1"},
		{"port", "abc"},
		{"port", "0"},
		{"update_stale_after", "soon"},
		{"command_timeout", "-1s"},
		{"tools.nope.binary", "/x"},
		{"tools.codex.color", "red"},
		{"tools.codex.disabled", "maybe"},
		{"tools.codex", "x"},
		{"tools..binary", "x"},
	} {
		key, val := kv[0], kv[1]
		e := newEnv(t)
		err := e.app.Settings.Set(ctx, key, val)
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("Set(%q,%q) err = %v", key, val, err)
		}
		for _, c := range e.settings.CallLog() {
			if c == "Save" {
				t.Errorf("Set(%q,%q) saved", key, val)
			}
		}
	}
}

func TestSettingsService_PortOutOfRange(t *testing.T) {
	e := newEnv(t)
	if err := e.app.Settings.Set(ctx, "port", "70000"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
}

func TestSettingsService_PutValidates(t *testing.T) {
	e := newEnv(t)
	bad := domain.DefaultSettings()
	bad.Port = 0
	if err := e.app.Settings.Put(ctx, bad); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
	good := domain.DefaultSettings()
	good.Port = 9000
	if err := e.app.Settings.Put(ctx, good); err != nil {
		t.Fatal(err)
	}
	if e.settings.Settings.Port != 9000 {
		t.Fatalf("saved %+v", e.settings.Settings)
	}
}

func TestSettingsService_Path(t *testing.T) {
	e := newEnv(t)
	if got := e.app.Settings.Path(); got != "/cfg/config.json" {
		t.Fatalf("path = %q", got)
	}
}

func TestSettingsService_LoadError(t *testing.T) {
	e := newEnv(t)
	boom := errors.New("boom")
	e.settings.Err = map[string]error{"Load": boom}
	if err := e.app.Settings.Set(ctx, "port", "1"); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestApp_UpdatesWired(t *testing.T) {
	if newEnv(t).app.Updates == nil {
		t.Fatal("Updates not wired")
	}
}

func TestSettingKeys_RoundTripThroughSet(t *testing.T) {
	sample := func(key string) string {
		switch {
		case key == "port":
			return "8123"
		case key == "update_stale_after":
			return "2h"
		case key == "command_timeout":
			return "3m"
		case strings.HasSuffix(key, ".disabled"):
			return "true"
		}
		return "/x/" + key
	}
	keys := app.SettingKeys()
	if len(keys) != 3+3*len(domain.AllToolIDs()) {
		t.Fatalf("keys = %v", keys)
	}
	for _, key := range keys {
		e := newEnv(t)
		if err := e.app.Settings.Set(ctx, key, sample(key)); err != nil {
			t.Fatalf("Set(%s): %v", key, err)
		}
		got, err := app.SettingValue(e.settings.Settings, key)
		if err != nil || got != sample(key) {
			t.Errorf("app.SettingValue(%s) = %q, %v; want %q", key, got, err, sample(key))
		}
	}
	if _, err := app.SettingValue(domain.DefaultSettings(), "bogus"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("unknown key err = %v", err)
	}
}

// TestSettingsService_OnChange pins I7: the hook sees every saved change,
// once, with the settings as saved, and nothing that failed.
func TestSettingsService_OnChange(t *testing.T) {
	e := newEnv(t)
	var seen []domain.Settings
	e.app.Settings.OnChange(func(st domain.Settings) { seen = append(seen, st) })

	put := domain.DefaultSettings()
	put.Port = 9000
	if err := e.app.Settings.Put(ctx, put); err != nil {
		t.Fatal(err)
	}
	if err := e.app.Settings.Set(ctx, "tools.omp.disabled", "true"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0].Port != 9000 || !seen[1].Tools[domain.OMP].Disabled || seen[1].Port != 9000 {
		t.Fatalf("seen %+v", seen)
	}

	bad := domain.DefaultSettings()
	bad.Port = 0
	if err := e.app.Settings.Put(ctx, bad); err == nil {
		t.Fatal("invalid Put saved")
	}
	if err := e.app.Settings.Set(ctx, "port", "nope"); err == nil {
		t.Fatal("invalid Set saved")
	}
	e.settings.Err = map[string]error{"Save": errors.New("disk full")}
	if err := e.app.Settings.Put(ctx, put); err == nil {
		t.Fatal("failed Save reported success")
	}
	if len(seen) != 2 {
		t.Fatalf("a failed change ran the hook: %+v", seen[2:])
	}
}
