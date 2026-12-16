package opencode

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

// shape is one of OpenCode's two config file layouts.
//
// V1 (opencode.ai/v1/docs): plugins are the "plugin" array of npm specs,
// where a local plugin may be a ["path", {options}] tuple; MCP servers sit
// directly in "mcp" (mcp.<name>), each with an "enabled" flag.
//
// V2 (the default docs since OpenCode 2): plugins are the "plugins" array of
// strings (npm specs, local paths or "-name"/"*" filter entries) and
// {"package", "options"} objects; MCP servers sit in mcp.servers.<name>, with
// a "disabled" flag (the inverse of enabled) and a {catalog, execution}
// timeout object.
//
// Each file is read in the shape detectShape finds, and every write keeps
// it. A file with no shape marker is written in the shape of the installed
// opencode, as a new file is (see newFileShape).
type shape int

const (
	shapeV1 shape = iota + 1
	shapeV2
)

func (s shape) String() string {
	switch s {
	case shapeV1:
		return "v1"
	case shapeV2:
		return "v2"
	}
	return "shape(" + strconv.Itoa(int(s)) + ")"
}

// detectShape finds a config file's shape: V2 when it has a top-level
// "plugins" key, or when mcp.servers is an object without a string "type"
// (a V1 server may be called "servers", but it then has a string type);
// otherwise V1. marked reports whether the file shows its shape at all: it
// is false when the file has no "plugin" or "plugins" key and no "mcp" (or
// an empty or null one), and such a file is read as V1 (there is nothing to
// read) while an edit gives it the shape of a new file (see editConfig). A
// document whose root is not an object is an error.
func detectShape(d *jsonedit.Doc) (sh shape, marked bool, err error) {
	var top map[string]json.RawMessage
	if _, err := d.Get("", &top); err != nil {
		return 0, false, err
	}
	if _, ok := top["plugins"]; ok {
		return shapeV2, true, nil
	}
	_, marked = top["plugin"]
	var mcp, servers map[string]json.RawMessage
	if raw, ok := top["mcp"]; ok {
		// An empty or null mcp says nothing; any other value is a marker,
		// even a malformed one (reading it then fails).
		if json.Unmarshal(raw, &mcp) != nil || len(mcp) > 0 {
			marked = true
		}
	}
	if json.Unmarshal(mcp["servers"], &servers) == nil && servers != nil {
		var typ string
		if raw, ok := servers["type"]; !ok || json.Unmarshal(raw, &typ) != nil {
			return shapeV2, true, nil
		}
	}
	return shapeV1, marked, nil
}

// newFileShape is the shape of a config file artio creates: V1 when the
// installed opencode reports a major version below 2, else V2 (the current
// default), including when there is no binary or its version is unknown.
func newFileShape(version string) shape {
	major, _, _ := strings.Cut(version, ".")
	if n, err := strconv.Atoi(major); err == nil && n < 2 {
		return shapeV1
	}
	return shapeV2
}

// pluginKey is the top-level key of the plugin array.
func (s shape) pluginKey() string {
	if s == shapeV2 {
		return "plugins"
	}
	return "plugin"
}

// serverTokens are the pointer tokens of server name (none: the servers
// object itself).
func (s shape) serverTokens(name ...string) []string {
	toks := []string{"mcp"}
	if s == shapeV2 {
		toks = append(toks, "servers")
	}
	return append(toks, name...)
}

// flagKey is the server key that records whether it is enabled.
func (s shape) flagKey() string {
	if s == shapeV2 {
		return "disabled"
	}
	return "enabled"
}

// flagValue is the flagKey value that means enabled.
func (s shape) flagValue(enabled bool) bool {
	if s == shapeV2 {
		return !enabled
	}
	return enabled
}

// isFilter reports whether a plugins string is a filter entry ("-name"
// excludes a plugin, "*" matches all), which names no plugin.
func isFilter(s string) bool {
	return strings.HasPrefix(s, "-") || strings.Contains(s, "*")
}

// isLocalPath reports whether a plugin spec is a local file or directory
// rather than an npm package.
func isLocalPath(s string) bool {
	for _, p := range []string{"./", "../", "/", "~/", "file:"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// splitSpec splits an npm spec at its version pin, the part after the last
// "@" that does not start the name ("@scope/bar@1.2.0" is "@scope/bar" and
// "1.2.0"). A spec holding ":" (a git or other URL spec) is not split.
func splitSpec(spec string) (name, version string) {
	if strings.Contains(spec, ":") {
		return spec, ""
	}
	if i := strings.LastIndex(spec, "@"); i > 0 {
		return spec[:i], spec[i+1:]
	}
	return spec, ""
}

// exactVersion matches an exact npm version (x.y.z, with an optional
// pre-release and build); anything else after "@" is a range or a tag.
var exactVersion = regexp.MustCompile(`^v?\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// exactPin reports whether a plugin's pin is an exact version, which
// OpenCode keeps; it updates a range or tag pin ("^1.2.0", "latest") itself.
func exactPin(pin string) bool {
	return exactVersion.MatchString(pin)
}

// pluginEntry is what one element of the plugin array names.
type pluginEntry struct {
	// id is the spec string, the "package" of a V2 object or the path of a
	// V1 tuple; "" when the element names no plugin (a filter entry, or a
	// form artio does not know), which is then never listed or matched.
	id string
	// object marks a V2 {"package", "options"} object.
	object bool
	// readOnly marks a local path or a V1 tuple: artio does not manage
	// those.
	readOnly bool
}

// parseEntry classifies one element of the plugin array.
func parseEntry(raw json.RawMessage) pluginEntry {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "" || isFilter(s) {
			return pluginEntry{}
		}
		return pluginEntry{id: s, readOnly: isLocalPath(s)}
	}
	var tuple []json.RawMessage
	if json.Unmarshal(raw, &tuple) == nil {
		if len(tuple) > 0 && json.Unmarshal(tuple[0], &s) == nil && s != "" && !isFilter(s) {
			return pluginEntry{id: s, readOnly: true}
		}
		return pluginEntry{}
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) == nil && json.Unmarshal(obj["package"], &s) == nil && s != "" && !isFilter(s) {
		return pluginEntry{id: s, object: true, readOnly: isLocalPath(s)}
	}
	return pluginEntry{}
}

// plugin is the entry as a domain.Plugin: an npm spec gives its package name
// and pin, a local path is its own Source.
func (e pluginEntry) plugin() domain.Plugin {
	p := domain.Plugin{ID: e.id, Name: e.id, Scope: domain.ScopeUser, ReadOnly: e.readOnly}
	if isLocalPath(e.id) {
		p.Source = e.id
		return p
	}
	p.Name, p.Version = splitSpec(e.id)
	return p
}

// mcpFromOpenCode converts one server object. type "local" is stdio, with
// the command array split into Command and Args and environment as Env;
// "remote" is http, with url and headers (a missing type is inferred from
// command or url, any other kept as the transport). The shape's flag gives
// Enabled, which defaults to true: OpenCode connects a server unless told
// not to. The members of environment and headers always land in the typed
// maps, stringified when needed, so that masking covers every value. Every
// other key (cwd, oauth, timeout, the other shape's flag, ...), and a known
// key whose value has an unexpected type, is kept in Extra so that an edit
// writes it back.
func mcpFromOpenCode(name string, raw map[string]any, sh shape) domain.MCPServer {
	s := domain.MCPServer{Name: name, Scope: domain.ScopeUser}
	extra := map[string]any{}
	typ := ""
	on := true
	for k, v := range raw {
		ok := true
		switch k {
		case "type":
			typ, ok = v.(string)
		case "command":
			var cmd []string
			if cmd, ok = stringList(v); ok && len(cmd) > 0 {
				s.Command = cmd[0]
				if len(cmd) > 1 {
					s.Args = cmd[1:]
				}
			} else {
				ok = false
			}
		case "environment":
			s.Env, ok = stringMap(v)
		case "url":
			s.URL, ok = v.(string)
		case "headers":
			s.Headers, ok = stringMap(v)
		case sh.flagKey():
			var flag bool
			if flag, ok = v.(bool); ok {
				on = flag == sh.flagValue(true)
			}
		default:
			ok = false
		}
		if !ok {
			extra[k] = v
		}
	}
	switch {
	case typ == "local":
		s.Transport = domain.TransportStdio
	case typ == "remote":
		s.Transport = domain.TransportHTTP
	case typ != "":
		s.Transport = domain.Transport(typ)
	case s.Command != "":
		s.Transport = domain.TransportStdio
	case s.URL != "":
		s.Transport = domain.TransportHTTP
	}
	s.Enabled = &on
	if len(extra) > 0 {
		s.Extra = extra
	}
	return s
}

// stringList accepts a JSON array of strings; ok is false for anything else.
func stringList(v any) ([]string, bool) {
	l, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, len(l))
	for i, e := range l {
		if out[i], ok = e.(string); !ok {
			return nil, false
		}
	}
	return out, true
}

// stringMap converts an environment or headers object; ok is false only
// when v is not an object. A member that is not a string is stringified
// (numbers and booleans in their JSON spelling, null as "", anything else
// as compact JSON) rather than split off into Extra, where masking would
// not cover it.
func stringMap(v any) (map[string]string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(m))
	for k, e := range m {
		switch x := e.(type) {
		case string:
			out[k] = x
		case nil:
			out[k] = ""
		case bool:
			out[k] = strconv.FormatBool(x)
		case float64:
			out[k] = strconv.FormatFloat(x, 'f', -1, 64)
		default:
			b, err := json.Marshal(x)
			if err != nil {
				out[k] = fmt.Sprint(x)
				continue
			}
			out[k] = string(b)
		}
	}
	return out, true
}
