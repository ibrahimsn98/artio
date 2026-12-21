// Package port declares the interfaces the application layer needs from
// tool adapters and storage.
package port

import (
	"context"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// ToolAdapter exposes one coding agent. Accessors return nil when the tool
// has no such resource.
type ToolAdapter interface {
	ID() domain.ToolID
	Info(ctx context.Context) (domain.Tool, error)
	Marketplaces() MarketplacePort // nil when the tool has no marketplaces
	Plugins() PluginPort
	Skills() SkillPort
	MCP() MCPPort // nil when the tool has no MCP
	Updates() UpdatePort
}

// MarketplacePort manages plugin marketplaces. Actions the tool lacks return
// domain.ErrNotSupported.
type MarketplacePort interface {
	List(ctx context.Context) ([]domain.Marketplace, error)
	Add(ctx context.Context, src domain.MarketplaceSource) (domain.OpResult, error)
	Remove(ctx context.Context, name string) (domain.OpResult, error)
	Update(ctx context.Context, name string) (domain.OpResult, error)
	// SetSource moves the marketplace to src, keeping the plugins installed
	// from it. It refuses before changing anything when the catalog at src
	// is named otherwise.
	SetSource(ctx context.Context, name string, src domain.MarketplaceSource) (domain.OpResult, error)
}

// PluginPort manages plugins.
type PluginPort interface {
	List(ctx context.Context) ([]domain.Plugin, error)
	Catalog(ctx context.Context) ([]domain.CatalogEntry, error)
	Install(ctx context.Context, id string) (domain.OpResult, error)
	Uninstall(ctx context.Context, id string) (domain.OpResult, error)
	SetEnabled(ctx context.Context, id string, enabled bool) (domain.OpResult, error)
	Update(ctx context.Context, id string) (domain.OpResult, error)
}

// SkillPort manages skills.
type SkillPort interface {
	List(ctx context.Context) ([]domain.Skill, error)
	Get(ctx context.Context, name string) (domain.SkillDetail, error)
	Delete(ctx context.Context, name string) (domain.OpResult, error)
	Update(ctx context.Context, name string) (domain.OpResult, error)
}

// MCPPort manages MCP servers. Values are unmasked; masking is the
// service's job.
type MCPPort interface {
	List(ctx context.Context) ([]domain.MCPServer, error)
	Get(ctx context.Context, name string) (domain.MCPServer, error)
	Add(ctx context.Context, s domain.MCPServer) (domain.OpResult, error)
	Update(ctx context.Context, s domain.MCPServer) (domain.OpResult, error)
	Remove(ctx context.Context, name string) (domain.OpResult, error)
	SetEnabled(ctx context.Context, name string, enabled bool) (domain.OpResult, error)
}

// UpdatePort checks a tool's installed items for newer versions.
type UpdatePort interface {
	Check(ctx context.Context) ([]domain.UpdateStatus, error)
}

// SettingsStore persists artio's settings.
type SettingsStore interface {
	Load(ctx context.Context) (domain.Settings, error)
	Save(ctx context.Context, s domain.Settings) error
	Path() string
}

// UpdateCache persists the last update report.
type UpdateCache interface {
	Load(ctx context.Context) (domain.UpdateReport, error)
	Save(ctx context.Context, r domain.UpdateReport) error
}

// Clock supplies the current time.
type Clock interface {
	Now() time.Time
}
