package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// MCPService manages MCP servers. Secrets are masked unless the caller asks to reveal them.
type MCPService struct {
	reg *Registry
}

func (s *MCPService) port(ctx context.Context, id domain.ToolID) (port.MCPPort, error) {
	return resolvePort(ctx, s.reg, id, func(a port.ToolAdapter) port.MCPPort { return a.MCP() })
}

// prepare checks the capability and resolves the port.
func (s *MCPService) prepare(ctx context.Context, id domain.ToolID, action domain.Action) (port.MCPPort, error) {
	if err := requireCap(ctx, s.reg, id, domain.KindMCP, action); err != nil {
		return nil, err
	}
	return s.port(ctx, id)
}

// List returns the configured servers; their secrets (see domain.MCPServer.Masked) are masked unless reveal is true.
func (s *MCPService) List(ctx context.Context, id domain.ToolID, reveal bool) ([]domain.MCPServer, error) {
	p, err := s.port(ctx, id)
	if err != nil {
		return nil, err
	}
	servers, err := p.List(ctx)
	if err != nil {
		return nil, err
	}
	if !reveal {
		for i := range servers {
			servers[i] = servers[i].Masked()
		}
	}
	return servers, nil
}

// Get returns one server; its secrets (see domain.MCPServer.Masked) are masked unless reveal is true.
func (s *MCPService) Get(ctx context.Context, id domain.ToolID, name string, reveal bool) (domain.MCPServer, error) {
	p, err := s.prepare(ctx, id, domain.ActView)
	if err != nil {
		return domain.MCPServer{}, err
	}
	srv, err := p.Get(ctx, name)
	if err != nil {
		return domain.MCPServer{}, fmt.Errorf("mcp server %q: %w", name, err)
	}
	if !reveal {
		srv = srv.Masked()
	}
	return srv, nil
}

// Add configures a new server; an existing name yields domain.ErrConflict.
func (s *MCPService) Add(ctx context.Context, id domain.ToolID, srv domain.MCPServer) (domain.OpResult, error) {
	if err := srv.Validate(); err != nil {
		return domain.OpResult{}, err
	}
	p, err := s.prepare(ctx, id, domain.ActAdd)
	if err != nil {
		return domain.OpResult{}, err
	}
	existing, err := p.List(ctx)
	if err != nil {
		return domain.OpResult{}, err
	}
	if slices.ContainsFunc(existing, func(e domain.MCPServer) bool { return e.Name == srv.Name }) {
		return domain.OpResult{}, fmt.Errorf("mcp server %q: %w", srv.Name, domain.ErrConflict)
	}
	res, err := p.Add(ctx, srv)
	if err != nil {
		err = fmt.Errorf("add mcp server %q: %w", srv.Name, err)
	}
	return withRestartHint(res, err)
}

// Update replaces a server. Masked values keep the stored secret (see domain.MCPServer.MergeSecrets).
func (s *MCPService) Update(ctx context.Context, id domain.ToolID, srv domain.MCPServer) (domain.OpResult, error) {
	p, err := s.prepare(ctx, id, domain.ActEdit)
	if err != nil {
		return domain.OpResult{}, err
	}
	prev, err := p.Get(ctx, srv.Name)
	if err != nil {
		return domain.OpResult{}, fmt.Errorf("update mcp server %q: %w", srv.Name, err)
	}
	merged := srv.MergeSecrets(prev)
	if err := merged.Validate(); err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.Update(ctx, merged)
	if err != nil {
		err = fmt.Errorf("update mcp server %q: %w", srv.Name, err)
	}
	return withRestartHint(res, err)
}

// Remove deletes a server.
func (s *MCPService) Remove(ctx context.Context, id domain.ToolID, name string) (domain.OpResult, error) {
	p, err := s.prepare(ctx, id, domain.ActRemove)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.Remove(ctx, name)
	if err != nil {
		err = fmt.Errorf("remove mcp server %q: %w", name, err)
	}
	return withRestartHint(res, err)
}

// SetEnabled enables or disables a server.
func (s *MCPService) SetEnabled(ctx context.Context, id domain.ToolID, name string, enabled bool) (domain.OpResult, error) {
	action := domain.ActDisable
	if enabled {
		action = domain.ActEnable
	}
	p, err := s.prepare(ctx, id, action)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.SetEnabled(ctx, name, enabled)
	if err != nil {
		err = fmt.Errorf("set mcp server %q enabled=%t: %w", name, enabled, err)
	}
	return withRestartHint(res, err)
}
