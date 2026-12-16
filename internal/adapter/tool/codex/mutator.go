package codex

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// checkArg rejects a value that must not reach the codex CLI: empty
// (`marketplace upgrade` with no name upgrades every git marketplace),
// option-like, or holding whitespace, control characters or invalid UTF-8.
// The argv also puts "--" before positional values; this is the second
// guard.
func checkArg(what, v string) error {
	switch {
	case v == "":
		return fmt.Errorf("%w: empty %s", domain.ErrInvalidArgument, what)
	case strings.HasPrefix(v, "-"):
		return fmt.Errorf("%w: %s %q must not start with '-'", domain.ErrInvalidArgument, what, v)
	case !utf8.ValidString(v) || strings.IndexFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0:
		return fmt.Errorf("%w: %s %q has whitespace or control characters", domain.ErrInvalidArgument, what, v)
	}
	return nil
}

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
