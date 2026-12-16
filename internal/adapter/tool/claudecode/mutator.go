package claudecode

import (
	"context"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// Add is not implemented yet.
func (marketplacePort) Add(context.Context, domain.MarketplaceSource) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Remove is not implemented yet.
func (marketplacePort) Remove(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Update is not implemented yet.
func (marketplacePort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Install is not implemented yet.
func (pluginPort) Install(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Uninstall is not implemented yet.
func (pluginPort) Uninstall(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// SetEnabled is not implemented yet.
func (pluginPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Update is not implemented yet.
func (pluginPort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Delete is not implemented yet.
func (skillPort) Delete(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Update is not implemented yet.
func (skillPort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Add is not implemented yet.
func (mcpPort) Add(context.Context, domain.MCPServer) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Update is not implemented yet.
func (mcpPort) Update(context.Context, domain.MCPServer) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// Remove is not implemented yet.
func (mcpPort) Remove(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}

// SetEnabled is unsupported: Claude Code has no MCP enabled flag.
func (mcpPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, domain.ErrNotSupported
}
