package pi

import (
	"context"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/domain"
)

var errPending = fmt.Errorf("%w: not implemented yet", domain.ErrNotSupported)

func (pluginPort) Install(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (pluginPort) Uninstall(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (pluginPort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (pluginPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (skillPort) Delete(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (skillPort) Update(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (mcpPort) Add(context.Context, domain.MCPServer) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (mcpPort) Update(context.Context, domain.MCPServer) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (mcpPort) Remove(context.Context, string) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
func (mcpPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, errPending
}
