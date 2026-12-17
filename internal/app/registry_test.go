package app

import (
	"context"
	"errors"
	"strings"
	"sync"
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
	r := NewRegistry()
	r.Replace([]port.ToolAdapter{fake(domain.Pi, true)}, []domain.ToolID{domain.OMP})
	_, err := r.Get(domain.OMP)
	if !errors.Is(err, domain.ErrNotFound) || err.Error() != `tool "omp" is disabled in settings (tools.omp.disabled)` {
		t.Fatalf("disabled: err = %v", err)
	}
	if _, err := r.Get(domain.Codex); !errors.Is(err, domain.ErrNotFound) || strings.Contains(err.Error(), "disabled") {
		t.Fatalf("absent: err = %v", err)
	}
}

// TestRegistry_Replace pins I7: Replace swaps the whole set, adapters and
// disabled tools, in one step.
func TestRegistry_Replace(t *testing.T) {
	r := NewRegistry(fake(domain.Pi, true), fake(domain.OMP, true))
	codex := fake(domain.Codex, true)
	r.Replace([]port.ToolAdapter{fake(domain.Pi, true), codex}, []domain.ToolID{domain.OMP})
	if a, err := r.Get(domain.Codex); err != nil || a != codex {
		t.Fatalf("Get(codex) = %v, %v", a, err)
	}
	if _, err := r.Get(domain.OMP); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("Get(omp) err = %v", err)
	}
	var ids []domain.ToolID
	for _, a := range r.All() {
		ids = append(ids, a.ID())
	}
	if len(ids) != 2 || ids[0] != domain.Codex || ids[1] != domain.Pi {
		t.Fatalf("All = %v", ids)
	}
	r.Replace([]port.ToolAdapter{fake(domain.OMP, true)}, nil)
	if _, err := r.Get(domain.OMP); err != nil {
		t.Fatalf("re-enabled omp: %v", err)
	}
}

// TestRegistry_ReplaceRaceSafe runs readers against Replace; -race fails it
// if the registry is not guarded.
func TestRegistry_ReplaceRaceSafe(t *testing.T) {
	r := NewRegistry(fake(domain.Pi, true))
	sets := [][]port.ToolAdapter{{fake(domain.Pi, true)}, {fake(domain.Pi, true), fake(domain.Codex, true)}}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := r.Get(domain.Pi); err != nil {
					t.Error(err)
					return
				}
				_ = r.All()
				_, _ = resolvePort(context.Background(), r, domain.Codex, port.ToolAdapter.MCP)
			}
		})
	}
	for i := range 200 {
		r.Replace(sets[i%2], []domain.ToolID{domain.OMP})
	}
	close(stop)
	wg.Wait()
	if len(r.All()) != 2 {
		t.Fatalf("last Replace not kept: %d adapters", len(r.All()))
	}
}
