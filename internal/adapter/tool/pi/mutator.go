package pi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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

// Package changes and `mcp remove` run the pi CLI; MCP add, edit and
// enable/disable edit mcp.json (never `pi mcp add`, whose --env would put
// secrets in argv); a skill delete removes its directory. Pi's parser is not
// known to accept "--" on these commands, so the argv has none: every user
// value goes through checkArg first, which refuses what could be read as an
// option. artio never passes -l/--local, --extensions, --all, --self or -y.

// pi runs `pi <args>`.
func (a *Adapter) pi(ctx context.Context, args ...string) (domain.OpResult, error) {
	return shared.RunCLI(ctx, a.o, a.binary(), args, "")
}

// checkArg rejects a value that must not reach the pi CLI as a positional
// argument: empty (`pi update` with no target updates Pi itself, not a
// package), option-like, or holding whitespace, control characters or
// invalid UTF-8.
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

// pkg runs `pi <verb> <source>`.
func (a *Adapter) pkg(ctx context.Context, verb, source string) (domain.OpResult, error) {
	if err := checkArg("package source", source); err != nil {
		return domain.OpResult{}, err
	}
	return a.pi(ctx, verb, source)
}

// Install runs `pi install <source>`.
func (p pluginPort) Install(ctx context.Context, id string) (domain.OpResult, error) {
	return p.pkg(ctx, "install", id)
}

// Uninstall runs `pi remove <source>`.
func (p pluginPort) Uninstall(ctx context.Context, id string) (domain.OpResult, error) {
	return p.pkg(ctx, "remove", id)
}

// Update runs `pi update <source>`. The source is never empty (checkArg):
// without a target, pi updates itself.
func (p pluginPort) Update(ctx context.Context, id string) (domain.OpResult, error) {
	return p.pkg(ctx, "update", id)
}

// SetEnabled is unsupported: Pi packages have no enabled flag.
func (pluginPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, fmt.Errorf("%w: pi packages have no enabled flag", domain.ErrNotSupported)
}

// Delete deletes a skill from <ConfigDir>/skills (a symlink loses only the
// link).
func (p skillPort) Delete(_ context.Context, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := p.findSkill(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	return shared.DeleteSkill(p.skillsDir(), s.Name)
}

// Update updates a shared-installer skill with the skills CLI; a user skill
// has no source to update from.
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

// member is one key of a server object.
type member struct {
	key string
	val any
}

// object is a JSON object whose members are written in order.
type object []member

// MarshalJSON writes the members in order.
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

// checkServer validates a server before it is written. A masked secret
// fails here: the service merges stored secrets in before calling the port.
// Pi has stdio and http servers only (it rejects sse), and a value that is
// not valid UTF-8, which encoding/json would silently change, is refused.
func checkServer(s domain.MCPServer) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if s.Transport != domain.TransportStdio && s.Transport != domain.TransportHTTP {
		return fmt.Errorf("%w: mcp server %q: pi has no %s transport", domain.ErrNotSupported, s.Name, s.Transport)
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

// serverObject is s as a Pi server object, the inverse of mcpFromPi: type,
// then command, args and env (stdio) or url and headers (http), then
// s.Extra's keys in name order (exactly those: an edit replaces the server,
// so a key Extra leaves out is removed), then the enabled flag. stored is
// the server as the file holds it, nil for a new one:
//   - a stored server without a "type" whose transport is s's keeps none;
//   - the flag is written when s.Enabled is false or the server already
//     has one; a nil s.Enabled keeps the stored flag.
func serverObject(s domain.MCPServer, stored map[string]any) object {
	var o object
	typed := map[string]bool{"type": true, "enabled": true}
	add := func(k string, v any) {
		o = append(o, member{k, v})
		typed[k] = true
	}
	typ := string(s.Transport)
	if s.Transport == domain.TransportHTTP && s.Extra["type"] == streamableHTTP {
		typ = streamableHTTP
	}
	_, hadType := stored["type"]
	if stored == nil || hadType || mcpFromPi(s.Name, stored).Transport != s.Transport || typ != string(s.Transport) {
		o = append(o, member{"type", typ})
	}
	switch s.Transport {
	case domain.TransportStdio:
		add("command", s.Command)
		if len(s.Args) > 0 {
			add("args", slices.Clone(s.Args))
		}
		if len(s.Env) > 0 {
			add("env", maps.Clone(s.Env))
		}
	case domain.TransportHTTP:
		add("url", s.URL)
		if len(s.Headers) > 0 {
			add("headers", maps.Clone(s.Headers))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(s.Extra)) {
		if !typed[k] {
			o = append(o, member{k, s.Extra[k]})
		}
	}
	old, had := stored["enabled"]
	switch {
	case s.Enabled == nil && had:
		o = append(o, member{"enabled", old})
	case s.Enabled != nil && (had || !*s.Enabled):
		o = append(o, member{"enabled", *s.Enabled})
	}
	return o
}

// sameJSON reports whether a and b encode to the same JSON (object keys
// sorted), so a stored 120.0 equals an incoming 120.
func sameJSON(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// mcpPointer addresses one server of mcp.json (a "/" in name is escaped).
func mcpPointer(name string, tokens ...string) string {
	return jsonedit.Pointer(append([]string{"mcpServers", name}, tokens...)...)
}

// editMCP edits mcp.json. With create, a missing file is created holding an
// empty mcpServers object. The result names the file; it never carries the
// server's content.
func (a *Adapter) editMCP(create bool, fn func(d *jsonedit.Doc) error) (domain.OpResult, error) {
	var opts fsx.EditOptions
	if create {
		opts.CreateIfMissing = []byte("{\"mcpServers\":{}}\n")
	}
	if err := shared.EditJSON(a.mcpPath(), opts, fn); err != nil {
		if !create && errors.Is(err, fs.ErrNotExist) {
			return domain.OpResult{}, fmt.Errorf("%w: %s does not exist", domain.ErrNotFound, a.mcpPath())
		}
		return domain.OpResult{}, err
	}
	return domain.OpResult{File: a.mcpPath(), RestartHint: true}, nil
}

// serverIn returns server name as the document being edited holds it; ok is
// false when there is none. A server of the wrong type gives a
// *fsx.ParseError naming the file.
func (a *Adapter) serverIn(d *jsonedit.Doc, name string) (map[string]any, bool, error) {
	var raw map[string]any
	ok, err := d.Get(mcpPointer(name), &raw)
	if err != nil {
		return nil, false, &fsx.ParseError{Path: a.mcpPath(), Err: err}
	}
	return raw, ok, nil
}

// Add writes a new server at the end of mcpServers, creating the file if
// needed.
func (p mcpPort) Add(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	return p.editMCP(true, func(d *jsonedit.Doc) error {
		if _, ok, err := p.serverIn(d, s.Name); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("%w: mcp server %q already exists in %s", domain.ErrConflict, s.Name, p.mcpPath())
		}
		return d.Set(mcpPointer(s.Name), serverObject(s, nil))
	})
}

// Update replaces a server with s, member by member: keys s does not have
// (Extra keys included) are removed, members whose value is unchanged keep
// their bytes and place, and new ones are appended.
func (p mcpPort) Update(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	return p.editMCP(false, func(d *jsonedit.Doc) error {
		stored, ok, err := p.serverIn(d, s.Name)
		if err != nil {
			return err
		}
		if !ok {
			return p.notFound(s.Name)
		}
		want := serverObject(s, stored)
		if stored == nil { // a null server: nothing to keep
			return d.Set(mcpPointer(s.Name), want)
		}
		keep := make(map[string]bool, len(want))
		for _, m := range want {
			keep[m.key] = true
		}
		for _, k := range slices.Sorted(maps.Keys(stored)) {
			if !keep[k] {
				if err := d.Remove(mcpPointer(s.Name, k)); err != nil {
					return err
				}
			}
		}
		for _, m := range want {
			if old, ok := stored[m.key]; ok && sameJSON(old, m.val) {
				continue
			}
			if err := d.Set(mcpPointer(s.Name, m.key), m.val); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetEnabled sets the server's "enabled" key; only that value changes, or
// is added. The server is never removed.
func (p mcpPort) SetEnabled(_ context.Context, name string, enabled bool) (domain.OpResult, error) {
	if name == "" {
		return domain.OpResult{}, fmt.Errorf("%w: mcp server name is empty", domain.ErrInvalidArgument)
	}
	return p.editMCP(false, func(d *jsonedit.Doc) error {
		if _, ok, err := p.serverIn(d, name); err != nil {
			return err
		} else if !ok {
			return p.notFound(name)
		}
		return d.Set(mcpPointer(name, "enabled"), enabled)
	})
}

// Remove runs `pi mcp remove <name>`. The server's secrets are masked in
// what the result and the error carry: argv has none, but the CLI may echo
// what it removed.
func (p mcpPort) Remove(ctx context.Context, name string) (domain.OpResult, error) {
	if err := checkArg("mcp server name", name); err != nil {
		return domain.OpResult{}, err
	}
	var secrets []string
	if s, err := p.getMCP(name); err == nil {
		secrets = secretsOf(s)
	}
	res, err := p.pi(ctx, "mcp", "remove", name)
	return redact(res, err, secrets)
}

// secretsOf lists the server's env and header values and the strings inside
// its auth and oauth blocks, longest first so that redact masks a secret
// before any shorter one inside it.
func secretsOf(s domain.MCPServer) []string {
	var out []string
	for _, m := range []map[string]string{s.Env, s.Headers} {
		for _, v := range m {
			if v != "" {
				out = append(out, v)
			}
		}
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if x != "" {
				out = append(out, x)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(s.Extra["auth"])
	walk(s.Extra["oauth"])
	slices.SortFunc(out, func(x, y string) int { return cmp.Compare(len(y), len(x)) })
	return out
}

// redact masks each secret in what shared.RunCLI returned: the output and,
// for a failed command, the *domain.CommandError's stderr.
func redact(res domain.OpResult, err error, secrets []string) (domain.OpResult, error) {
	if len(secrets) == 0 {
		return res, err
	}
	mask := func(s string) string {
		for _, v := range secrets {
			s = strings.ReplaceAll(s, v, domain.SecretMask)
		}
		return s
	}
	res.Output = mask(res.Output)
	var ce *domain.CommandError
	if errors.As(err, &ce) {
		masked := *ce
		masked.Stderr = mask(ce.Stderr)
		err = &masked
	}
	return res, err
}
