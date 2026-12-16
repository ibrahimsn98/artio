package app

import (
	"context"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// App bundles the application services the CLI and HTTP API call.
type App struct {
	Tools        *ToolService
	Marketplaces *MarketplaceService
	Plugins      *PluginService
	Skills       *SkillService
	MCP          *MCPService
	Updates      *UpdateService
	Settings     *SettingsService
}

// New wires the services together.
func New(reg *Registry, settings port.SettingsStore, cache port.UpdateCache, clock port.Clock) *App {
	return &App{
		Tools:        &ToolService{reg: reg},
		Marketplaces: &MarketplaceService{reg: reg},
		Plugins:      &PluginService{reg: reg, cache: cache},
		Skills:       &SkillService{reg: reg, cache: cache},
		MCP:          &MCPService{reg: reg},
		Updates:      &UpdateService{reg: reg, settings: settings, cache: cache, clock: clock},
		Settings:     &SettingsService{store: settings},
	}
}

// requireCap fails with domain.ErrToolNotDetected when the tool is missing and
// domain.ErrNotSupported when it lacks the capability, before any port is used.
func requireCap(ctx context.Context, reg *Registry, id domain.ToolID, kind domain.ResourceKind, action domain.Action) error {
	a, err := reg.Get(id)
	if err != nil {
		return err
	}
	info, err := a.Info(ctx)
	if err != nil {
		return err
	}
	if !info.Detected {
		return fmt.Errorf("tool %q: %w", id, domain.ErrToolNotDetected)
	}
	if !info.Capabilities.Supports(kind, action) {
		return fmt.Errorf("tool %q: %s %s: %w", id, kind, action, domain.ErrNotSupported)
	}
	return nil
}

// withRestartHint marks a successful mutation result.
func withRestartHint(res domain.OpResult, err error) (domain.OpResult, error) {
	if err != nil {
		return res, err
	}
	res.RestartHint = true
	return res, nil
}

// availableRefs returns the Refs of kind items for tool id that the cached
// update report marks as StateAvailable.
func availableRefs(ctx context.Context, cache port.UpdateCache, id domain.ToolID, kind domain.ResourceKind) ([]string, error) {
	report, err := cache.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("load update report: %w", err)
	}
	var refs []string
	for _, it := range report.Items {
		if it.Tool == id && it.Kind == kind && it.State == domain.StateAvailable {
			refs = append(refs, it.Ref)
		}
	}
	return refs, nil
}
