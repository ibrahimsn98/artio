// Package app holds the application services.
package app

import (
	"context"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// Registry holds the tool adapters, ordered by domain.AllToolIDs.
type Registry struct {
	ordered []port.ToolAdapter
	byID    map[domain.ToolID]port.ToolAdapter
}

// NewRegistry builds a registry. Adapters with unknown IDs are kept after the
// known ones, in the order given.
func NewRegistry(adapters ...port.ToolAdapter) *Registry {
	r := &Registry{byID: make(map[domain.ToolID]port.ToolAdapter, len(adapters))}
	for _, a := range adapters {
		r.byID[a.ID()] = a
	}
	seen := make(map[domain.ToolID]bool, len(adapters))
	for _, id := range domain.AllToolIDs() {
		if a, ok := r.byID[id]; ok {
			r.ordered = append(r.ordered, a)
			seen[id] = true
		}
	}
	for _, a := range adapters {
		if !seen[a.ID()] {
			seen[a.ID()] = true
			r.ordered = append(r.ordered, r.byID[a.ID()])
		}
	}
	return r
}

// Get returns the adapter for id, or domain.ErrNotFound.
func (r *Registry) Get(id domain.ToolID) (port.ToolAdapter, error) {
	a, ok := r.byID[id]
	if !ok {
		return nil, fmt.Errorf("tool %q: %w", id, domain.ErrNotFound)
	}
	return a, nil
}

// All returns the adapters in domain.AllToolIDs order.
func (r *Registry) All() []port.ToolAdapter {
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
