package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func fake(id domain.ToolID, detected bool) *apptest.FakeAdapter {
	return &apptest.FakeAdapter{Tool: domain.Tool{ID: id, Detected: detected}}
}

func TestRegistry_AllOrdered(t *testing.T) {
	ids := domain.AllToolIDs()
	var in []port.ToolAdapter
	for i := len(ids) - 1; i >= 0; i-- {
		in = append(in, fake(ids[i], true))
	}
	got := NewRegistry(in...).All()
	if len(got) != len(ids) {
		t.Fatalf("len = %d, want %d", len(got), len(ids))
	}
	for i, a := range got {
		if a.ID() != ids[i] {
			t.Errorf("All()[%d] = %s, want %s", i, a.ID(), ids[i])
		}
	}
}

func TestRegistry_GetUnknown(t *testing.T) {
	_, err := NewRegistry(fake(domain.Codex, true)).Get(domain.Pi)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestResolvePort_NotDetected(t *testing.T) {
	a := fake(domain.Codex, false)
	a.MCPPort = &apptest.FakeMCP{}
	_, err := resolvePort(context.Background(), NewRegistry(a), domain.Codex, port.ToolAdapter.MCP)
	if !errors.Is(err, domain.ErrToolNotDetected) {
		t.Fatalf("err = %v, want ErrToolNotDetected", err)
	}
}

func TestResolvePort_NilPort(t *testing.T) {
	_, err := resolvePort(context.Background(), NewRegistry(fake(domain.Codex, true)), domain.Codex, port.ToolAdapter.MCP)
	if !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("err = %v, want ErrNotSupported", err)
	}
}

func TestResolvePort_OK(t *testing.T) {
	a := fake(domain.Codex, true)
	a.MCPPort = &apptest.FakeMCP{}
	p, err := resolvePort(context.Background(), NewRegistry(a), domain.Codex, port.ToolAdapter.MCP)
	if err != nil || p == nil {
		t.Fatalf("p = %v, err = %v", p, err)
	}
}

func TestRegistry_DisabledTool(t *testing.T) {
	r := NewRegistry(&apptest.FakeAdapter{Tool: domain.Tool{ID: domain.Pi}})
	r.Disable(domain.OMP)
	_, err := r.Get(domain.OMP)
	if !errors.Is(err, domain.ErrNotFound) || err.Error() != `tool "omp" is disabled in settings (tools.omp.disabled)` {
		t.Fatalf("disabled: err = %v", err)
	}
	if _, err := r.Get(domain.Codex); !errors.Is(err, domain.ErrNotFound) || strings.Contains(err.Error(), "disabled") {
		t.Fatalf("absent: err = %v", err)
	}
}
