package omp

import (
	"context"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/domain"
)

var errTodo = fmt.Errorf("%w: not yet", domain.ErrNotSupported)

func (marketplacePort) Add(context.Context, domain.MarketplaceSource) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (marketplacePort) Remove(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (marketplacePort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (pluginPort) Install(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (pluginPort) Uninstall(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (pluginPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (pluginPort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (skillPort) Delete(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (skillPort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (mcpPort) Add(context.Context, domain.MCPServer) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (mcpPort) Update(context.Context, domain.MCPServer) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (mcpPort) Remove(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
func (mcpPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, errTodo
}
