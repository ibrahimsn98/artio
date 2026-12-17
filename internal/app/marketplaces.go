package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// MarketplaceService manages plugin marketplaces.
type MarketplaceService struct {
	reg   *Registry
	cache port.UpdateCache
}

func (s *MarketplaceService) port(ctx context.Context, id domain.ToolID) (port.MarketplacePort, error) {
	return resolvePort(ctx, s.reg, id, func(a port.ToolAdapter) port.MarketplacePort { return a.Marketplaces() })
}

// List returns the tool's marketplaces.
func (s *MarketplaceService) List(ctx context.Context, id domain.ToolID) ([]domain.Marketplace, error) {
	p, err := s.port(ctx, id)
	if err != nil {
		return nil, err
	}
	return p.List(ctx)
}

// Add registers a marketplace. The source is validated before anything runs.
func (s *MarketplaceService) Add(ctx context.Context, id domain.ToolID, src domain.MarketplaceSource) (domain.OpResult, error) {
	if err := src.Validate(); err != nil {
		return domain.OpResult{}, err
	}
	if strings.HasPrefix(src.Ref, "-") {
		return domain.OpResult{}, fmt.Errorf("marketplace ref %q looks like an option: %w", src.Ref, domain.ErrInvalidArgument)
	}
	if err := requireCap(ctx, s.reg, id, domain.KindMarketplace, domain.ActAdd); err != nil {
		return domain.OpResult{}, err
	}
	p, err := s.port(ctx, id)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.Add(ctx, src)
	if err != nil {
		err = fmt.Errorf("add marketplace %q: %w", src.Value, err)
	}
	return withRestartHint(res, err)
}

// Remove deletes a marketplace and drops it from the cached update report.
func (s *MarketplaceService) Remove(ctx context.Context, id domain.ToolID, name string) (domain.OpResult, error) {
	if err := requireCap(ctx, s.reg, id, domain.KindMarketplace, domain.ActRemove); err != nil {
		return domain.OpResult{}, err
	}
	p, err := s.port(ctx, id)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.Remove(ctx, name)
	if err != nil {
		return res, fmt.Errorf("remove marketplace %q: %w", name, err)
	}
	forgetUpdate(ctx, s.cache, id, domain.KindMarketplace, name)
	return withRestartHint(res, nil)
}

// Update refreshes a marketplace and drops it from the cached update report.
func (s *MarketplaceService) Update(ctx context.Context, id domain.ToolID, name string) (domain.OpResult, error) {
	if err := requireCap(ctx, s.reg, id, domain.KindMarketplace, domain.ActUpdate); err != nil {
		return domain.OpResult{}, err
	}
	p, err := s.port(ctx, id)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.Update(ctx, name)
	if err != nil {
		return res, fmt.Errorf("update marketplace %q: %w", name, err)
	}
	forgetUpdate(ctx, s.cache, id, domain.KindMarketplace, name)
	return withRestartHint(res, nil)
}
