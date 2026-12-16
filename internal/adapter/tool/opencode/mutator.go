package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

// Every change is a file edit. OpenCode has no command for them (V1 cannot
// remove an MCP server, V2 documents no mcp or plugin commands), so no tool
// command runs: a result names the edited file and has no Commands, and no
// server value ever reaches a result or an error. Plugins and servers are
// edited in the config file with jsonedit, in the file's own shape, keeping
// its comments and layout; OpenCode keeps no lock file beside it.

// newFileTemplate is a config file artio creates, before the edit adds its
// key.
var newFileTemplate = []byte("{\n  \"$schema\": \"https://opencode.ai/config.json\"\n}\n")

// editConfig edits the config file in place, in its detected shape; fn gets
// the document, the shape and the file's path. With create, a missing file
// is created as opencode.json from newFileTemplate; without, a missing file
// gives domain.ErrNotFound. A file with no shape marker (a new one, or one
// with no plugin array and no servers yet) gets the shape of the installed
// opencode (see newFileShape); only then is opencode asked for its version.
// The result names the file.
func (a *Adapter) editConfig(ctx context.Context, create bool, fn func(d *jsonedit.Doc, sh shape, path string) error) (domain.OpResult, error) {
	path := a.configPath()
	var opts fsx.EditOptions
	if create {
		opts.CreateIfMissing = newFileTemplate
	}
	err := shared.EditJSON(path, opts, func(d *jsonedit.Doc) error {
		sh, marked, err := detectShape(d)
		if err != nil {
			return &fsx.ParseError{Path: path, Err: err}
		}
		if !marked {
			sh = newFileShape(shared.ToolVersion(ctx, a.o, a.binary(), parseVersion))
		}
		return fn(d, sh, path)
	})
	if err != nil {
		if !create && errors.Is(err, fs.ErrNotExist) {
			return domain.OpResult{}, fmt.Errorf("%w: %s does not exist", domain.ErrNotFound, path)
		}
		return domain.OpResult{}, err
	}
	return domain.OpResult{File: path, RestartHint: true}, nil
}

// jsonString encodes s as a JSON string without HTML escaping.
func jsonString(s string) (json.RawMessage, error) {
	return marshal(s)
}

// marshal encodes v like jsonedit does: without HTML escaping.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// checkSpec validates an npm spec to install: not empty, not option-like,
// no whitespace, control characters or invalid UTF-8, and neither a filter
// entry nor a local path (local plugins are read-only in artio).
func checkSpec(spec string) error {
	bad := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }
	switch {
	case spec == "":
		return fmt.Errorf("%w: empty plugin spec", domain.ErrInvalidArgument)
	case strings.HasPrefix(spec, "-"):
		return fmt.Errorf("%w: plugin spec %q must not start with '-'", domain.ErrInvalidArgument, spec)
	case !utf8.ValidString(spec) || strings.IndexFunc(spec, bad) >= 0:
		return fmt.Errorf("%w: plugin spec %q has whitespace or control characters", domain.ErrInvalidArgument, spec)
	case isFilter(spec):
		return fmt.Errorf("%w: %q is a plugin filter entry, not a plugin", domain.ErrInvalidArgument, spec)
	case isLocalPath(spec):
		return fmt.Errorf("%w: %q is a local plugin; artio installs npm plugins only", domain.ErrInvalidArgument, spec)
	}
	return nil
}

// findEntry returns the index and entry of the first element of arr whose
// plugin ID is id; ok is false when there is none.
func findEntry(arr []json.RawMessage, id string) (i int, e pluginEntry, ok bool) {
	for i, raw := range arr {
		if e := parseEntry(raw); e.id != "" && e.id == id {
			return i, e, true
		}
	}
	return -1, pluginEntry{}, false
}

func readOnlyPlugin(id string) error {
	return fmt.Errorf("%w: plugin %q is a local plugin; edit it in OpenCode's config", domain.ErrReadOnly, id)
}

// notInConfig explains a plugin ID the config file does not list: a local
// plugin file is read-only, anything else is not found.
func (a *Adapter) notInConfig(id string) error {
	if local, err := a.localPlugins(); err == nil && slices.ContainsFunc(local, func(p domain.Plugin) bool { return p.ID == id }) {
		return fmt.Errorf("%w: plugin %q is a local plugin file in %s", domain.ErrReadOnly, id, a.configDir)
	}
	return fmt.Errorf("%w: plugin %q in %s", domain.ErrNotFound, id, a.configPath())
}

// setPlugins writes arr as the shape's plugin array. jsonedit cannot
// address array elements, so the whole array is rewritten: elements keep
// their values and key order (they are raw JSON), comments inside the
// array are lost, and everything around it stays byte for byte.
func setPlugins(d *jsonedit.Doc, sh shape, arr []json.RawMessage) error {
	if arr == nil {
		arr = []json.RawMessage{}
	}
	return d.Set(jsonedit.Pointer(sh.pluginKey()), arr)
}

// Install appends spec to the plugin array ("plugin" in V1, "plugins" in
// V2), creating the config file if needed; OpenCode installs the package
// when it starts. A plugin of the same package already listed is a
// conflict.
func (p pluginPort) Install(ctx context.Context, spec string) (domain.OpResult, error) {
	if err := checkSpec(spec); err != nil {
		return domain.OpResult{}, err
	}
	raw, err := jsonString(spec)
	if err != nil {
		return domain.OpResult{}, err
	}
	name, _ := splitSpec(spec)
	return p.editConfig(ctx, true, func(d *jsonedit.Doc, sh shape, path string) error {
		arr, err := pluginArray(d, sh, path)
		if err != nil {
			return err
		}
		for _, el := range arr {
			e := parseEntry(el)
			if e.id == "" {
				continue
			}
			if n, _ := splitSpec(e.id); e.id == spec || (!isLocalPath(e.id) && n == name) {
				return fmt.Errorf("%w: plugin %q is already in %s as %q", domain.ErrConflict, spec, path, e.id)
			}
		}
		return setPlugins(d, sh, append(arr, raw))
	})
}

// Uninstall removes the element whose plugin ID is id (a spec string or a
// V2 object's package). Local plugins are read-only; filter entries are
// not plugins and are never removed.
func (p pluginPort) Uninstall(ctx context.Context, id string) (domain.OpResult, error) {
	if id == "" {
		return domain.OpResult{}, fmt.Errorf("%w: empty plugin id", domain.ErrInvalidArgument)
	}
	res, err := p.editConfig(ctx, false, func(d *jsonedit.Doc, sh shape, path string) error {
		arr, err := pluginArray(d, sh, path)
		if err != nil {
			return err
		}
		i, e, ok := findEntry(arr, id)
		switch {
		case !ok:
			return domain.ErrNotFound
		case e.readOnly:
			return readOnlyPlugin(id)
		}
		return setPlugins(d, sh, slices.Delete(slices.Clone(arr), i, i+1))
	})
	if errors.Is(err, domain.ErrNotFound) {
		return domain.OpResult{}, p.notInConfig(id)
	}
	return res, err
}

// SetEnabled is unsupported: OpenCode plugins have no enabled flag.
func (pluginPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, fmt.Errorf("%w: opencode plugins have no enabled flag", domain.ErrNotSupported)
}

// Update re-pins a plugin pinned to an exact version at npm's latest one
// (name@latest), changing only that element; a V2 object keeps its options.
// OpenCode itself updates an unpinned plugin, or one pinned to a range or
// tag, when it starts, so those are unsupported. When latest is not newer
// than the pin (see versionState) nothing is written and the result names
// no file.
func (p pluginPort) Update(ctx context.Context, id string) (domain.OpResult, error) {
	if id == "" {
		return domain.OpResult{}, fmt.Errorf("%w: empty plugin id", domain.ErrInvalidArgument)
	}
	e, err := p.configEntry(id)
	if err != nil {
		return domain.OpResult{}, err
	}
	if e.readOnly {
		return domain.OpResult{}, readOnlyPlugin(id)
	}
	name, pin := splitSpec(id)
	switch {
	case pin == "":
		return domain.OpResult{}, fmt.Errorf("%w: plugin %q is not pinned: unpinned plugins update when OpenCode starts", domain.ErrNotSupported, id)
	case !exactPin(pin):
		return domain.OpResult{}, fmt.Errorf("%w: plugin %q is pinned to the range or tag %q, which OpenCode updates when it starts", domain.ErrNotSupported, id, pin)
	case p.o.Remote == nil:
		return domain.OpResult{}, errors.New("no remote client configured for npm lookups")
	}
	latest, err := p.o.Remote.NPMLatest(ctx, name)
	if err != nil {
		return domain.OpResult{}, fmt.Errorf("latest version of %s: %w", name, err)
	}
	if versionState(pin, latest) != domain.StateAvailable {
		// Nothing newer to move to (npm's latest is the pin, older, or a
		// pre-release over a release): no edit, so no file and no restart.
		return domain.OpResult{Output: id + " is already at the latest version " + pin}, nil
	}
	next := name + "@" + latest
	return p.editConfig(ctx, false, func(d *jsonedit.Doc, sh shape, path string) error {
		arr, err := pluginArray(d, sh, path)
		if err != nil {
			return err
		}
		i, e, ok := findEntry(arr, id)
		switch {
		case !ok:
			return fmt.Errorf("%w: plugin %q in %s", domain.ErrNotFound, id, path)
		case e.readOnly:
			return readOnlyPlugin(id)
		}
		el, err := withSpec(arr[i], e, next)
		if err != nil {
			return &fsx.ParseError{Path: path, Err: err}
		}
		arr = slices.Clone(arr)
		arr[i] = el
		return setPlugins(d, sh, arr)
	})
}

// configEntry returns the config file's plugin entry with ID id.
func (a *Adapter) configEntry(id string) (pluginEntry, error) {
	c, err := a.loadConfig()
	if err != nil {
		return pluginEntry{}, err
	}
	if c.doc != nil {
		arr, err := pluginArray(c.doc, c.shape, c.path)
		if err != nil {
			return pluginEntry{}, err
		}
		if _, e, ok := findEntry(arr, id); ok {
			return e, nil
		}
	}
	return pluginEntry{}, a.notInConfig(id)
}

// withSpec returns element raw naming spec instead: a string becomes spec,
// a V2 object gets spec as its package, keeping its other members and their
// order.
func withSpec(raw json.RawMessage, e pluginEntry, spec string) (json.RawMessage, error) {
	if !e.object {
		return jsonString(spec)
	}
	d, err := jsonedit.Parse(raw)
	if err != nil {
		return nil, err
	}
	if err := d.Set(jsonedit.Pointer("package"), spec); err != nil {
		return nil, err
	}
	return d.Bytes(), nil
}

// Delete deletes a skill from the directory it is in, skills/ or skill/ (a
// symlink loses only the link).
func (p skillPort) Delete(_ context.Context, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := p.findSkill(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	return shared.DeleteSkill(filepath.Dir(s.Path), name)
}

// Update updates a shared-installer skill with the skills CLI; a user
// skill has no source to update from.
func (p skillPort) Update(ctx context.Context, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := p.findSkill(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	if s.Origin == domain.OriginShared {
		return shared.UpdateSharedSkill(ctx, p.o, name)
	}
	return domain.OpResult{}, fmt.Errorf("%w: skill %q has no source to update from", domain.ErrNotSupported, name)
}

// checkServer validates a server before it is written. A masked secret
// fails here: the service merges stored secrets in before calling the
// port. OpenCode has local (stdio) and remote (http) servers only. A value
// that is not valid UTF-8, which encoding/json would silently change, is
// refused by its field or key, never its value.
func checkServer(s domain.MCPServer) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if s.Transport != domain.TransportStdio && s.Transport != domain.TransportHTTP {
		return fmt.Errorf("%w: mcp server %q: opencode has no %s transport", domain.ErrNotSupported, s.Name, s.Transport)
	}
	if !utf8.ValidString(s.Name) || !utf8.ValidString(s.Command) || !utf8.ValidString(s.URL) ||
		slices.ContainsFunc(s.Args, func(a string) bool { return !utf8.ValidString(a) }) {
		return fmt.Errorf("%w: mcp server %q: name, command, args or url is not valid UTF-8", domain.ErrInvalidArgument, s.Name)
	}
	for what, m := range map[string]map[string]string{"environment": s.Env, "header": s.Headers} {
		for k, v := range m {
			if !utf8.ValidString(k) || !utf8.ValidString(v) {
				return fmt.Errorf("%w: mcp server %q: %s %q is not valid UTF-8", domain.ErrInvalidArgument, s.Name, what, k)
			}
		}
	}
	return nil
}

// member is one key of a server object.
type member struct {
	key string
	val any
}

// object is a JSON object whose members are written in order.
type object []member

// MarshalJSON writes the members in order, without HTML escaping.
func (o object) MarshalJSON() ([]byte, error) {
	b := []byte{'{'}
	for i, m := range o {
		k, err := marshal(m.key)
		if err != nil {
			return nil, err
		}
		v, err := marshal(m.val)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			b = append(b, ',')
		}
		b = append(append(append(b, k...), ':'), v...)
	}
	return append(b, '}'), nil
}

// serverObject is s as an OpenCode server object in shape sh, the inverse
// of mcpFromOpenCode: type, then command and environment (local) or url
// and headers (remote), then s.Extra's keys in name order (exactly those:
// an edit replaces the server, so a key Extra leaves out is removed), then
// the shape's flag. The flag is written when s.Enabled is not the default
// (enabled) or when stored, the server as the file holds it, already has
// it; a nil s.Enabled keeps the stored flag.
func serverObject(s domain.MCPServer, sh shape, stored map[string]any) object {
	var o object
	typed := map[string]bool{}
	add := func(k string, v any) {
		o = append(o, member{k, v})
		typed[k] = true
	}
	switch s.Transport {
	case domain.TransportStdio:
		add("type", "local")
		add("command", append([]string{s.Command}, s.Args...))
		if len(s.Env) > 0 {
			add("environment", maps.Clone(s.Env))
		}
	case domain.TransportHTTP:
		add("type", "remote")
		add("url", s.URL)
		if len(s.Headers) > 0 {
			add("headers", maps.Clone(s.Headers))
		}
	}
	flag := sh.flagKey()
	for _, k := range slices.Sorted(maps.Keys(s.Extra)) {
		if !typed[k] && k != flag {
			o = append(o, member{k, s.Extra[k]})
		}
	}
	old, had := stored[flag]
	switch {
	case s.Enabled == nil && had:
		o = append(o, member{flag, old})
	case s.Enabled != nil && (had || !*s.Enabled):
		o = append(o, member{flag, sh.flagValue(*s.Enabled)})
	}
	return o
}

// serverIn returns server name as the document being edited holds it; ok
// is false when there is none. A servers object or server of the wrong
// type gives a *fsx.ParseError naming path.
func serverIn(d *jsonedit.Doc, sh shape, name, path string) (map[string]any, bool, error) {
	var raw map[string]any
	ok, err := d.Get(jsonedit.Pointer(sh.serverTokens(name)...), &raw)
	if err != nil {
		return nil, false, &fsx.ParseError{Path: path, Err: err}
	}
	return raw, ok, nil
}

// sameJSON reports whether a and b encode to the same JSON (object keys
// sorted), so a stored 30000.0 equals an incoming 30000.
func sameJSON(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// Add writes a new server at the end of the shape's servers object
// (mcp.<name> in V1, mcp.servers.<name> in V2), creating the file if
// needed.
func (p mcpPort) Add(ctx context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	return p.editConfig(ctx, true, func(d *jsonedit.Doc, sh shape, path string) error {
		if _, ok, err := serverIn(d, sh, s.Name, path); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("%w: mcp server %q already exists in %s", domain.ErrConflict, s.Name, path)
		}
		return d.Set(jsonedit.Pointer(sh.serverTokens(s.Name)...), serverObject(s, sh, nil))
	})
}

// Update replaces a server with s, member by member: keys s does not have
// (Extra keys included) are removed, members whose value is unchanged keep
// their bytes and place, and new ones are appended.
func (p mcpPort) Update(ctx context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	return p.editConfig(ctx, false, func(d *jsonedit.Doc, sh shape, path string) error {
		stored, ok, err := serverIn(d, sh, s.Name, path)
		if err != nil {
			return err
		}
		if !ok {
			return p.mcpNotFound(s.Name)
		}
		want := serverObject(s, sh, stored)
		if stored == nil { // a null server: nothing to keep
			return d.Set(jsonedit.Pointer(sh.serverTokens(s.Name)...), want)
		}
		at := func(key string) string { return jsonedit.Pointer(sh.serverTokens(s.Name, key)...) }
		keep := make(map[string]bool, len(want))
		for _, m := range want {
			keep[m.key] = true
		}
		for _, k := range slices.Sorted(maps.Keys(stored)) {
			if !keep[k] {
				if err := d.Remove(at(k)); err != nil {
					return err
				}
			}
		}
		for _, m := range want {
			if old, ok := stored[m.key]; ok && sameJSON(old, m.val) {
				continue
			}
			if err := d.Set(at(m.key), m.val); err != nil {
				return err
			}
		}
		return nil
	})
}

// Remove removes a server.
func (p mcpPort) Remove(ctx context.Context, name string) (domain.OpResult, error) {
	if name == "" {
		return domain.OpResult{}, fmt.Errorf("%w: mcp server name is empty", domain.ErrInvalidArgument)
	}
	return p.editConfig(ctx, false, func(d *jsonedit.Doc, sh shape, path string) error {
		if _, ok, err := serverIn(d, sh, name, path); err != nil {
			return err
		} else if !ok {
			return p.mcpNotFound(name)
		}
		return d.Remove(jsonedit.Pointer(sh.serverTokens(name)...))
	})
}

// SetEnabled sets the shape's flag ("enabled" in V1, "disabled" in V2);
// only that value changes, or is added. The server is never removed.
func (p mcpPort) SetEnabled(ctx context.Context, name string, enabled bool) (domain.OpResult, error) {
	if name == "" {
		return domain.OpResult{}, fmt.Errorf("%w: mcp server name is empty", domain.ErrInvalidArgument)
	}
	return p.editConfig(ctx, false, func(d *jsonedit.Doc, sh shape, path string) error {
		if _, ok, err := serverIn(d, sh, name, path); err != nil {
			return err
		} else if !ok {
			return p.mcpNotFound(name)
		}
		return d.Set(jsonedit.Pointer(sh.serverTokens(name, sh.flagKey())...), sh.flagValue(enabled))
	})
}
