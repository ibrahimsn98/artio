package app

import (
	"context"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// ToolService reports the supported coding agents.
type ToolService struct {
	reg *Registry
}

// List returns every tool, detected or not.
func (s *ToolService) List(ctx context.Context) ([]domain.Tool, error) {
	adapters := s.reg.All()
	out := make([]domain.Tool, 0, len(adapters))
	for _, a := range adapters {
		info, err := a.Info(ctx)
		if err != nil {
			return nil, fmt.Errorf("tool %q: %w", a.ID(), err)
		}
		out = append(out, info)
	}
	return out, nil
}

// Get returns one tool, or domain.ErrNotFound.
func (s *ToolService) Get(ctx context.Context, id domain.ToolID) (domain.Tool, error) {
	a, err := s.reg.Get(id)
	if err != nil {
		return domain.Tool{}, err
	}
	info, err := a.Info(ctx)
	if err != nil {
		return domain.Tool{}, fmt.Errorf("tool %q: %w", id, err)
	}
	return info, nil
}
