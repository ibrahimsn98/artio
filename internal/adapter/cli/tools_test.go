package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func errorsIs(err, target error) bool { return errors.Is(err, target) }

func sampleTools() []domain.Tool {
	caps := domain.Capabilities{}
	return []domain.Tool{
		{ID: domain.ClaudeCode, Name: "Claude Code", ConfigDir: "/h/.claude", Binary: "/bin/claude", Version: "2.1.0", Detected: true, Capabilities: caps},
		{ID: domain.Pi, Name: "Pi"},
	}
}

func TestToolsCmd_Table(t *testing.T) {
	h := newHarness(t, sampleTools()...)
	if err := h.run("tools"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(h.out.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("lines = %q", lines)
	}
	for _, col := range []string{"ID", "NAME", "DETECTED", "CONFIG DIR", "VERSION", "BINARY"} {
		if !strings.Contains(lines[0], col) {
			t.Errorf("header missing %s: %q", col, lines[0])
		}
	}
	if f := strings.Fields(lines[1]); f[0] != "claude-code" || f[len(f)-1] != "/bin/claude" {
		t.Errorf("row 1 = %q", lines[1])
	}
	if !strings.Contains(lines[2], "no") || !strings.HasSuffix(lines[2], "-") {
		t.Errorf("undetected row should show no and '-': %q", lines[2])
	}
}

func TestToolsCmd_JSON(t *testing.T) {
	h := newHarness(t, sampleTools()...)
	if err := h.run("-o", "json", "tools"); err != nil {
		t.Fatal(err)
	}
	var got []apidto.Tool
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, h.out.String())
	}
	if len(got) != 2 || got[0].ID != "claude-code" {
		t.Fatalf("got %+v", got)
	}
}

func TestToolsCmd_JSONEmpty(t *testing.T) {
	h := newHarness(t)
	if err := h.run("--output=json", "tools"); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "[]\n" {
		t.Fatalf("got %q", h.out.String())
	}
}

func TestVersionCmd(t *testing.T) {
	h := newHarness(t)
	if err := h.run("version"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h.out.String(), "artio ") {
		t.Fatalf("got %q", h.out.String())
	}
}
