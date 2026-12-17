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
	// SecretExtra names the top-level Extra keys whose values hold secrets
	// (an OAuth client secret, an auth token, an env or headers value of an
	// unexpected shape). Adapters declare them on read; Masked masks every
	// string under them. It is never written to a tool's config.
	SecretExtra []string
	Scope       Scope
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
	for _, k := range slices.Sorted(maps.Keys(s.Extra)) {
		if hasMask(s.Extra[k]) {
			return fmt.Errorf("%w: mcp server %q: extra %q has a masked value with no stored secret", ErrInvalidArgument, s.Name, k)
		}
	}
	return nil
}

// Masked returns a deep copy with every Env and Headers value, and every
// string under a SecretExtra key of Extra (in nested objects and arrays
// too), replaced by SecretMask. Other Extra values are kept.
func (s MCPServer) Masked() MCPServer {
	out := s.clone()
	for k := range out.Env {
		out.Env[k] = SecretMask
	}
	for k := range out.Headers {
		out.Headers[k] = SecretMask
	}
	for _, k := range out.SecretExtra {
		if v, ok := out.Extra[k]; ok {
			out.Extra[k] = maskStrings(v)
		}
	}
	return out
}

// MergeSecrets returns a copy where values equal to SecretMask take prev's
// value for the same key. Under prev's SecretExtra keys, a masked string in
// Extra takes the string prev holds at the same path (object member by
// member, array element by index); a mask with no stored string there is
// kept, and Validate rejects it.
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
	for _, k := range prev.SecretExtra {
		if v, ok := out.Extra[k]; ok {
			out.Extra[k] = restoreMasked(v, prev.Extra[k])
		}
	}
	return out
}

// maskStrings returns a copy of v, a decoded JSON or TOML value, with every
// string replaced by SecretMask. Numbers, booleans and null are kept.
func maskStrings(v any) any {
	switch x := v.(type) {
	case string:
		return SecretMask
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = maskStrings(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = maskStrings(e)
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(x))
		for k := range x {
			out[k] = SecretMask
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i := range x {
			out[i] = SecretMask
		}
		return out
	}
	return v
}

// restoreMasked returns a copy of v with each SecretMask string replaced by
// the string old holds at the same path, where there is one.
func restoreMasked(v, old any) any {
	switch x := v.(type) {
	case string:
		if o, ok := old.(string); ok && x == SecretMask {
			return o
		}
		return x
	case map[string]any:
		om, _ := old.(map[string]any)
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = restoreMasked(e, om[k])
		}
		return out
	case []any:
		ol, _ := old.([]any)
		out := make([]any, len(x))
		for i, e := range x {
			var o any
			if i < len(ol) {
				o = ol[i]
			}
			out[i] = restoreMasked(e, o)
		}
		return out
	}
	return v
}

// hasMask reports whether SecretMask is v or a string anywhere inside it.
func hasMask(v any) bool {
	switch x := v.(type) {
	case string:
		return x == SecretMask
	case map[string]any:
		for _, e := range x {
			if hasMask(e) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if hasMask(e) {
				return true
			}
		}
	case map[string]string:
		for _, e := range x {
			if e == SecretMask {
				return true
			}
		}
	case []string:
		return slices.Contains(x, SecretMask)
	}
	return false
}

func (s MCPServer) clone() MCPServer {
	out := s
	out.Args = slices.Clone(s.Args)
	out.Env = maps.Clone(s.Env)
	out.Headers = maps.Clone(s.Headers)
	out.Extra = maps.Clone(s.Extra)
	out.SecretExtra = slices.Clone(s.SecretExtra)
	if s.Enabled != nil {
		v := *s.Enabled
		out.Enabled = &v
	}
	return out
}
