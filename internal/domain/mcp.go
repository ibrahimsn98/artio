package domain

import (
	"fmt"
	"maps"
	"slices"
)

// Transport is how an MCP server is reached.
type Transport string

// Known transports.
const (
	TransportStdio Transport = "stdio"
	TransportHTTP  Transport = "http"
	TransportSSE   Transport = "sse"
	TransportWS    Transport = "ws"
)

// SecretMask replaces secret values in anything shown to users.
const SecretMask = "••••••" //nolint:gosec // display placeholder, not a credential

// MCPServer is a configured MCP server.
type MCPServer struct {
	Name      string
	Transport Transport
	Command   string
	Args      []string
	Env       map[string]string
	URL       string
	Headers   map[string]string
	// Enabled is nil when the tool has no enabled state.
	Enabled *bool
	// Extra holds tool-specific keys artio round-trips untouched.
	Extra map[string]any
	Scope Scope
}

// Validate checks required fields and rejects unresolved SecretMask values.
func (s MCPServer) Validate() error {
	if s.Name == "" {
		return fmt.Errorf("%w: mcp server name is empty", ErrInvalidArgument)
	}
	switch s.Transport {
	case TransportStdio:
		if s.Command == "" {
			return fmt.Errorf("%w: mcp server %q: stdio needs a command", ErrInvalidArgument, s.Name)
		}
	case TransportHTTP, TransportSSE, TransportWS:
		if s.URL == "" {
			return fmt.Errorf("%w: mcp server %q: %s needs a url", ErrInvalidArgument, s.Name, s.Transport)
		}
	default:
		return fmt.Errorf("%w: mcp server %q: unknown transport %q", ErrInvalidArgument, s.Name, s.Transport)
	}
	for _, m := range []map[string]string{s.Env, s.Headers} {
		for k, v := range m {
			if v == SecretMask {
				return fmt.Errorf("%w: mcp server %q: %q has a masked value with no stored secret", ErrInvalidArgument, s.Name, k)
			}
		}
	}
	return nil
}

// Masked returns a deep copy with every Env and Headers value replaced by SecretMask.
func (s MCPServer) Masked() MCPServer {
	out := s.clone()
	for k := range out.Env {
		out.Env[k] = SecretMask
	}
	for k := range out.Headers {
		out.Headers[k] = SecretMask
	}
	return out
}

// MergeSecrets returns a copy where values equal to SecretMask take prev's value for the same key.
func (s MCPServer) MergeSecrets(prev MCPServer) MCPServer {
	out := s.clone()
	merge := func(dst, old map[string]string) {
		for k, v := range dst {
			if pv, ok := old[k]; ok && v == SecretMask {
				dst[k] = pv
			}
		}
	}
	merge(out.Env, prev.Env)
	merge(out.Headers, prev.Headers)
	return out
}

func (s MCPServer) clone() MCPServer {
	out := s
	out.Args = slices.Clone(s.Args)
	out.Env = maps.Clone(s.Env)
	out.Headers = maps.Clone(s.Headers)
	out.Extra = maps.Clone(s.Extra)
	if s.Enabled != nil {
		v := *s.Enabled
		out.Enabled = &v
	}
	return out
}
