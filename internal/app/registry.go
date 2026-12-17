// Package app holds the application services.
package app

import (
	"context"
	"fmt"
	"sync"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// Registry holds the tool adapters, ordered by domain.AllToolIDs. It is
// safe for concurrent use: Replace swaps the whole set while requests read
// it, and an adapter a caller already holds stays usable.
type Registry struct {
	mu       sync.RWMutex
	ordered  []port.ToolAdapter
	byID     map[domain.ToolID]port.ToolAdapter
	disabled map[domain.ToolID]bool
}

// NewRegistry builds a registry. Adapters with unknown IDs are kept after the
// known ones, in the order given.
func NewRegistry(adapters ...port.ToolAdapter) *Registry {
	r := &Registry{}
	r.Replace(adapters, nil)
	return r
}

// Replace swaps in a new set: adapters, ordered as NewRegistry orders them,
// and disabled, the tools the settings turn off (tools.<id>.disabled),
// which the composition root leaves out and Get reports as disabled. The
// composition root calls it when the settings change.
func (r *Registry) Replace(adapters []port.ToolAdapter, disabled []domain.ToolID) {
	byID := make(map[domain.ToolID]port.ToolAdapter, len(adapters))
	for _, a := range adapters {
		byID[a.ID()] = a
	}
	ordered := make([]port.ToolAdapter, 0, len(byID))
	seen := make(map[domain.ToolID]bool, len(adapters))
	for _, id := range domain.AllToolIDs() {
		if a, ok := byID[id]; ok {
			ordered = append(ordered, a)
			seen[id] = true
		}
	}
	for _, a := range adapters {
		if !seen[a.ID()] {
			seen[a.ID()] = true
			ordered = append(ordered, byID[a.ID()])
		}
	}
	off := make(map[domain.ToolID]bool, len(disabled))
	for _, id := range disabled {
		off[id] = true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ordered, r.byID, r.disabled = ordered, byID, off
}

// Get returns the adapter for id, or an error wrapping domain.ErrNotFound
// that says when the settings disable the tool.
func (r *Registry) Get(id domain.ToolID) (port.ToolAdapter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.byID[id]
	if !ok {
		if r.disabled[id] {
			return nil, disabledError(id)
		}
		return nil, fmt.Errorf("tool %q: %w", id, domain.ErrNotFound)
	}
	return a, nil
}

// disabledError is the not-found error for a tool the settings disable.
type disabledError domain.ToolID

func (e disabledError) Error() string {
	return fmt.Sprintf("tool %q is disabled in settings (tools.%s.disabled)", string(e), string(e))
}

func (disabledError) Unwrap() error { return domain.ErrNotFound }

// All returns the adapters in domain.AllToolIDs order.
func (r *Registry) All() []port.ToolAdapter {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]port.ToolAdapter(nil), r.ordered...)
}

// resolvePort finds the adapter for id, requires the tool to be detected, and
// picks one of its ports. A nil port yields domain.ErrNotSupported.
func resolvePort[P any](ctx context.Context, r *Registry, id domain.ToolID, pick func(port.ToolAdapter) P) (P, error) {
	var zero P
	a, err := r.Get(id)
	if err != nil {
		return zero, err
	}
	info, err := a.Info(ctx)
	if err != nil {
		return zero, err
	}
	if !info.Detected {
		return zero, fmt.Errorf("tool %q: %w", id, domain.ErrToolNotDetected)
	}
	p := pick(a)
	if any(p) == nil {
		return zero, fmt.Errorf("tool %q: %w", id, domain.ErrNotSupported)
	}
	return p, nil
}
