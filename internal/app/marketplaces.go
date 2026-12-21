package app

import (
	"context"
	"fmt"
	"slices"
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

// SetSource moves a marketplace to src, keeping the plugins installed from
// it. The source is validated, and a move to the source the marketplace
// already has is refused, before the tool is asked. Afterwards the tool must
// list the marketplace from src, else the result is an ErrConflict that says
// what it lists. The marketplace's cached update result is dropped: it
// compared the old source.
func (s *MarketplaceService) SetSource(ctx context.Context, id domain.ToolID, name string, src domain.MarketplaceSource) (domain.OpResult, error) {
	if err := src.Validate(); err != nil {
		return domain.OpResult{}, err
	}
	if strings.HasPrefix(src.Ref, "-") {
		return domain.OpResult{}, fmt.Errorf("marketplace ref %q looks like an option: %w", src.Ref, domain.ErrInvalidArgument)
	}
	if err := requireCap(ctx, s.reg, id, domain.KindMarketplace, domain.ActEdit); err != nil {
		return domain.OpResult{}, err
	}
	p, err := s.port(ctx, id)
	if err != nil {
		return domain.OpResult{}, err
	}
	cur, err := findMarketplace(ctx, p, name)
	if err != nil {
		return domain.OpResult{}, err
	}
	if domain.SameSource(cur.Source, src) {
		return domain.OpResult{}, fmt.Errorf("%w: marketplace %q already uses %s", domain.ErrInvalidArgument, name, describeSource(src))
	}
	res, err := p.SetSource(ctx, name, src)
	if err != nil {
		return res, fmt.Errorf("change the source of marketplace %q: %w", name, err)
	}
	now, err := findMarketplace(ctx, p, name)
	switch {
	case err != nil:
		return res, fmt.Errorf("%w: after the change, %s does not list marketplace %q: %w", domain.ErrConflict, id.DisplayName(), name, err)
	case !domain.SameSource(now.Source, src):
		return res, fmt.Errorf("%w: after the change, %s lists marketplace %q from %s, not %s",
			domain.ErrConflict, id.DisplayName(), name, describeSource(now.Source), describeSource(src))
	}
	forgetUpdate(ctx, s.cache, id, domain.KindMarketplace, name)
	return withRestartHint(res, nil)
}

// findMarketplace returns the tool's marketplace called name, or an error
// wrapping domain.ErrNotFound.
func findMarketplace(ctx context.Context, p port.MarketplacePort, name string) (domain.Marketplace, error) {
	all, err := p.List(ctx)
	if err != nil {
		return domain.Marketplace{}, err
	}
	i := slices.IndexFunc(all, func(m domain.Marketplace) bool { return m.Name == name })
	if i < 0 {
		return domain.Marketplace{}, fmt.Errorf("%w: marketplace %q", domain.ErrNotFound, name)
	}
	return all[i], nil
}

// describeSource names a source in a message: its value, and its ref if any.
func describeSource(s domain.MarketplaceSource) string {
	if s.Ref != "" {
		return s.Value + " at ref " + s.Ref
	}
	return s.Value
}
