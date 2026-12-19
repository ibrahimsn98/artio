package app

import (
	"context"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// PluginService manages plugins.
type PluginService struct {
	reg   *Registry
	cache port.UpdateCache
}

func (s *PluginService) port(ctx context.Context, id domain.ToolID) (port.PluginPort, error) {
	return resolvePort(ctx, s.reg, id, func(a port.ToolAdapter) port.PluginPort { return a.Plugins() })
}

// mutate checks the capability, resolves the port and runs fn.
func (s *PluginService) mutate(ctx context.Context, id domain.ToolID, action domain.Action, verb, pluginID string, fn func(port.PluginPort) (domain.OpResult, error)) (domain.OpResult, error) {
	if err := requireCap(ctx, s.reg, id, domain.KindPlugin, action); err != nil {
		return domain.OpResult{}, err
	}
	p, err := s.port(ctx, id)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := fn(p)
	if err != nil {
		err = fmt.Errorf("%s plugin %q: %w", verb, pluginID, err)
	}
	return withRestartHint(res, err)
}

// List returns the installed plugins.
func (s *PluginService) List(ctx context.Context, id domain.ToolID) ([]domain.Plugin, error) {
	p, err := s.port(ctx, id)
	if err != nil {
		return nil, err
	}
	return p.List(ctx)
}

// Catalog returns the plugins available from the tool's marketplaces.
func (s *PluginService) Catalog(ctx context.Context, id domain.ToolID) ([]domain.CatalogEntry, error) {
	if err := requireCap(ctx, s.reg, id, domain.KindPlugin, domain.ActList); err != nil {
		return nil, err
	}
	p, err := s.port(ctx, id)
	if err != nil {
		return nil, err
	}
	return p.Catalog(ctx)
}

// Install installs a plugin.
func (s *PluginService) Install(ctx context.Context, id domain.ToolID, pluginID string) (domain.OpResult, error) {
	return s.mutate(ctx, id, domain.ActAdd, "install", pluginID, func(p port.PluginPort) (domain.OpResult, error) {
		return p.Install(ctx, pluginID)
	})
}

// Uninstall removes a plugin and drops it from the cached update report.
func (s *PluginService) Uninstall(ctx context.Context, id domain.ToolID, pluginID string) (domain.OpResult, error) {
	res, err := s.mutate(ctx, id, domain.ActRemove, "uninstall", pluginID, func(p port.PluginPort) (domain.OpResult, error) {
		return p.Uninstall(ctx, pluginID)
	})
	if err == nil {
		forgetUpdate(ctx, s.cache, id, domain.KindPlugin, pluginID)
	}
	return res, err
}

// Update updates a plugin and drops it from the cached update report. It
// drops the plugin's marketplace as well: every tool whose marketplaces can
// be in the report refreshes it before updating the plugin.
func (s *PluginService) Update(ctx context.Context, id domain.ToolID, pluginID string) (domain.OpResult, error) {
	res, err := s.mutate(ctx, id, domain.ActUpdate, "update", pluginID, func(p port.PluginPort) (domain.OpResult, error) {
		return p.Update(ctx, pluginID)
	})
	if err == nil {
		forgetUpdate(ctx, s.cache, id, domain.KindPlugin, pluginID)
		_, mkt := domain.SplitPluginID(pluginID)
		forgetUpdate(ctx, s.cache, id, domain.KindMarketplace, mkt)
	}
	return res, err
}

// SetEnabled enables or disables a plugin.
func (s *PluginService) SetEnabled(ctx context.Context, id domain.ToolID, pluginID string, enabled bool) (domain.OpResult, error) {
	action, verb := domain.ActDisable, "disable"
	if enabled {
		action, verb = domain.ActEnable, "enable"
	}
	return s.mutate(ctx, id, action, verb, pluginID, func(p port.PluginPort) (domain.OpResult, error) {
		return p.SetEnabled(ctx, pluginID, enabled)
	})
}

// UpdateAll updates every plugin the cached report marks as available. It
// stops at the first error and returns the results gathered so far.
func (s *PluginService) UpdateAll(ctx context.Context, id domain.ToolID) ([]domain.OpResult, error) {
	if err := requireCap(ctx, s.reg, id, domain.KindPlugin, domain.ActUpdate); err != nil {
		return nil, err
	}
	refs, err := availableRefs(ctx, s.cache, id, domain.KindPlugin)
	if err != nil {
		return nil, err
	}
	var results []domain.OpResult
	for _, ref := range refs {
		res, err := s.Update(ctx, id, ref)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}
