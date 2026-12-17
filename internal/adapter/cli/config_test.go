package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestConfigPath(t *testing.T) {
	h := newHarness(t)
	if err := h.run("config", "path"); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "/cfg/artio/config.json\n" {
		t.Fatalf("got %q", h.out.String())
	}
}

func TestConfigGet_Table(t *testing.T) {
	h := newHarness(t)
	if err := h.run("config", "get"); err != nil {
		t.Fatal(err)
	}
	s := h.out.String()
	for _, want := range []string{"KEY", "VALUE", "port", "7777", "update_stale_after", "6h", "command_timeout", "tools.codex.binary"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
}

func TestConfigGet_JSON(t *testing.T) {
	h := newHarness(t)
	if err := h.run("-o", "json", "config", "get"); err != nil {
		t.Fatal(err)
	}
	var got apidto.Settings
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Port != 7777 || got.Path == nil || *got.Path != "/cfg/artio/config.json" {
		t.Fatalf("got %+v", got)
	}
}

func TestConfigGet_Key(t *testing.T) {
	h := newHarness(t)
	h.settings.Settings.Tools = map[domain.ToolID]domain.ToolOverride{domain.Codex: {Binary: "/x/codex", Disabled: true}}
	for key, want := range map[string]string{
		"port":                 "7777\n",
		"command_timeout":      "2m\n",
		"tools.codex.binary":   "/x/codex\n",
		"tools.codex.disabled": "true\n",
		"tools.pi.config_dir":  "\n",
		"tools.pi.disabled":    "false\n",
	} {
		h.out.Reset()
		if err := h.run("config", "get", key); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if h.out.String() != want {
			t.Errorf("%s = %q, want %q", key, h.out.String(), want)
		}
	}
}

func TestConfigGet_UnknownKeyExit2(t *testing.T) {
	h := newHarness(t)
	for _, key := range []string{"nope", "tools.vim.binary", "tools.pi.nope", "tools.pi"} {
		if got := ExitCode(h.run("config", "get", key)); got != 2 {
			t.Errorf("%s: exit %d, want 2", key, got)
		}
	}
}

func TestConfigSet(t *testing.T) {
	h := newHarness(t)
	if err := h.run("config", "set", "port", "8080"); err != nil {
		t.Fatal(err)
	}
	if h.settings.Settings.Port != 8080 {
		t.Fatalf("port = %d", h.settings.Settings.Port)
	}
}

func TestConfigSet_InvalidKeyExit2(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{
		{"config", "set", "bogus", "1"},
		{"config", "set", "port", "abc"},
		{"config", "set", "tools.vim.binary", "x"},
	} {
		if got := ExitCode(h.run(args...)); got != 2 {
			t.Errorf("%v: exit %d, want 2", args, got)
		}
	}
}
