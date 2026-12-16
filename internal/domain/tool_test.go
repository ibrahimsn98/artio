package domain

import (
	"errors"
	"reflect"
	"testing"
)

func TestAllToolIDs_Order(t *testing.T) {
	want := []ToolID{"claude-code", "codex", "omp", "opencode", "pi"}
	if got := AllToolIDs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestParseToolID(t *testing.T) {
	id, err := ParseToolID("omp")
	if err != nil || id != OMP {
		t.Fatalf("got %v, %v", id, err)
	}
	if _, err := ParseToolID("vim"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("want ErrInvalidArgument, got %v", err)
	}
}

func TestDisplayName(t *testing.T) {
	want := map[ToolID]string{ClaudeCode: "Claude Code", Codex: "Codex", OMP: "OMP", OpenCode: "OpenCode", Pi: "Pi"}
	for id, name := range want {
		if got := id.DisplayName(); got != name {
			t.Errorf("%s: got %q want %q", id, got, name)
		}
	}
}

func TestCapabilities_GetMissing(t *testing.T) {
	c := Capabilities{}
	if got := c.Get(KindPlugin, ActAdd); got.Supported {
		t.Fatal("missing capability must be unsupported")
	}
	if c.Supports(KindSkill, ActList) {
		t.Fatal("missing capability must be unsupported")
	}
	var nilCaps Capabilities
	if nilCaps.Supports(KindMCP, ActView) {
		t.Fatal("nil map must be unsupported")
	}
}

func TestCapabilities_Get(t *testing.T) {
	c := Capabilities{KindPlugin: {ActUpdate: {Supported: true, Via: ViaCLI, Command: "claude plugin update {id}"}}}
	if got := c.Get(KindPlugin, ActUpdate); !got.Supported || got.Via != ViaCLI {
		t.Fatalf("got %+v", got)
	}
	if !c.Supports(KindPlugin, ActUpdate) || c.Supports(KindPlugin, ActAdd) {
		t.Fatal("Supports mismatch")
	}
}
