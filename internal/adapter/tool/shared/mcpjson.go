package shared

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// MCPFromClaudeJSON converts one entry of a Claude-shaped "mcpServers"
// object (Claude Code's ~/.claude.json, OMP's mcp.json). A missing "type"
// means stdio when there is a command and http when there is only a url.
// Unknown keys, and known keys whose value has an unexpected JSON type, are
// kept in Extra so that MCPToClaudeJSON writes them back unchanged. The
// members of an "env" or "headers" object always land in the typed maps,
// stringified when needed (see stringMap), so that domain masking covers
// every value; an "env" or "headers" of another shape (an array, a string)
// lands in Extra and is declared in SecretExtra. Claude has no enabled flag,
// so Enabled stays nil.
func MCPFromClaudeJSON(name string, raw map[string]any) domain.MCPServer {
	s := domain.MCPServer{Name: name, Scope: domain.ScopeUser}
	extra := map[string]any{}
	typ := ""
	for k, v := range raw {
		ok := true
		switch k {
		case "type":
			typ, ok = v.(string)
		case "command":
			s.Command, ok = v.(string)
		case "url":
			s.URL, ok = v.(string)
		case "args":
			s.Args, ok = StringList(v)
		case "env":
			s.Env, ok = stringMap(v)
		case "headers":
			s.Headers, ok = stringMap(v)
		default:
			ok = false
		}
		if !ok {
			extra[k] = v
		}
	}
	switch {
	case typ != "":
		s.Transport = domain.Transport(typ)
	case s.Command != "":
		s.Transport = domain.TransportStdio
	case s.URL != "":
		s.Transport = domain.TransportHTTP
	}
	if len(extra) > 0 {
		s.Extra = extra
	}
	DeclareSecretExtra(&s, "env", "headers")
	return s
}

// DeclareSecretExtra adds to s.SecretExtra each of keys that s.Extra holds,
// keeping the list sorted and without duplicates, so that domain masking
// covers every string under them. Keys absent from Extra are not declared.
func DeclareSecretExtra(s *domain.MCPServer, keys ...string) {
	for _, k := range keys {
		if _, ok := s.Extra[k]; ok && !slices.Contains(s.SecretExtra, k) {
			s.SecretExtra = append(s.SecretExtra, k)
		}
	}
	slices.Sort(s.SecretExtra)
}

// MCPToClaudeJSON is the inverse of MCPFromClaudeJSON: Extra is merged
// back, the typed fields win over it, and empty fields are omitted.
// Enabled is not written (Claude has no such key).
func MCPToClaudeJSON(s domain.MCPServer) map[string]any {
	out := maps.Clone(s.Extra)
	if out == nil {
		out = map[string]any{}
	}
	if s.Transport != "" {
		out["type"] = string(s.Transport)
	}
	if s.Command != "" {
		out["command"] = s.Command
	}
	if len(s.Args) > 0 {
		out["args"] = append([]string(nil), s.Args...)
	}
	if len(s.Env) > 0 {
		out["env"] = maps.Clone(s.Env)
	}
	if s.URL != "" {
		out["url"] = s.URL
	}
	if len(s.Headers) > 0 {
		out["headers"] = maps.Clone(s.Headers)
	}
	return out
}

// claudeKeyOrder is the order MCPToClaudeObject writes the typed keys in.
var claudeKeyOrder = []string{"type", "command", "args", "env", "url", "headers"}

// MCPToClaudeObject is MCPToClaudeJSON as an ordered object, for
// UpdateMembers: the typed keys first, then Extra's keys in name order.
// stored is the server as the file holds it, nil for a new one: a stored
// server without a "type" whose transport s keeps gets none, since the
// tool infers it from command or url.
func MCPToClaudeObject(s domain.MCPServer, stored map[string]any) Object {
	m := MCPToClaudeJSON(s)
	if _, hadType := stored["type"]; stored != nil && !hadType && MCPFromClaudeJSON(s.Name, stored).Transport == s.Transport {
		delete(m, "type")
	}
	o := make(Object, 0, len(m))
	for _, k := range claudeKeyOrder {
		if v, ok := m[k]; ok {
			o = append(o, Member{Key: k, Val: v})
			delete(m, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		o = append(o, Member{Key: k, Val: m[k]})
	}
	return o
}

// stringMap converts an "env" or "headers" JSON object (map[string]any
// after decoding, or map[string]string); ok is false only when v is not an
// object. Every member is kept in the result, never split off into Extra,
// so that each is masked by its own key. Non-string members are stringified (see
// envValue) and are written back by MCPToClaudeJSON as JSON strings, which
// is how the tools read env values and headers anyway.
func stringMap(v any) (map[string]string, bool) {
	switch m := v.(type) {
	case map[string]string:
		return maps.Clone(m), true
	case map[string]any:
		out := make(map[string]string, len(m))
		for k, e := range m {
			out[k] = envValue(e)
		}
		return out, true
	}
	return nil, false
}

// envValue renders a decoded JSON value as an env or header string: strings
// as is, numbers and booleans in their JSON spelling, null as "", and
// arrays or objects (never valid values) as their compact JSON text, so any
// secret inside them is still masked with the member.
func envValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
