package cli

import (
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestToolFlag(t *testing.T) {
	h := newHarness(t)
	root := NewRootCmd(h.d)
	if err := root.ParseFlags([]string{"--tool", "codex"}); err != nil {
		t.Fatal(err)
	}
	id, set, err := toolFlag(root)
	if err != nil || !set || id != domain.Codex {
		t.Fatalf("got %v %v %v", id, set, err)
	}
	if _, err := requireTool(root); err != nil {
		t.Fatal(err)
	}
	if err := root.ParseFlags([]string{"--tool", ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := requireTool(root); ExitCode(err) != 2 {
		t.Fatalf("missing --tool: exit %d (%v), want 2", ExitCode(err), err)
	}
}
