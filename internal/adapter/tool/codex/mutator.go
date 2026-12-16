package codex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/tomledit"
)

// Marketplace changes, plugin install, uninstall and update, and MCP
// server removal run the codex CLI. Its parser (clap) honours "--", so the
// argv puts the options first, then "--", then the user's values, which
// checkArg, checkRef, checkPluginID or a domain validator has checked too.
// artio never passes -c/--config, --enable/--disable or --sparse, and codex
// has no --yes. Plugin enable/disable and MCP add, edit, enable and disable
// edit config.toml in place with tomledit; Codex keeps no lock file beside
// it.

// codex runs `codex <args>` with empty stdin.
func (a *Adapter) codex(ctx context.Context, args ...string) (domain.OpResult, error) {
	return shared.RunCLI(ctx, a.o, a.binary(), args, "")
}

// checkArg rejects a value that must not reach the codex CLI: empty
// (`marketplace upgrade` with no name upgrades every git marketplace),
// option-like, or holding whitespace, control characters or invalid UTF-8.
// The argv also puts "--" before positional values; this is the second
// guard.
func checkArg(what, v string) error {
	return checkValue(what, v, false)
}

// checkLocalPath is checkArg for a local marketplace path, which may hold
// spaces ("Application Support"): the CLI runs without a shell and "--"
// guards options. Control characters are still refused.
func checkLocalPath(v string) error {
	return checkValue("local marketplace path", v, true)
}

func checkValue(what, v string, spaces bool) error {
	bad := func(r rune) bool { return unicode.IsControl(r) || (!spaces && unicode.IsSpace(r)) }
	switch {
	case v == "":
		return fmt.Errorf("%w: empty %s", domain.ErrInvalidArgument, what)
	case strings.HasPrefix(v, "-"):
		return fmt.Errorf("%w: %s %q must not start with '-'", domain.ErrInvalidArgument, what, v)
	case !utf8.ValidString(v) || strings.IndexFunc(v, bad) >= 0:
		return fmt.Errorf("%w: %s %q has whitespace or control characters", domain.ErrInvalidArgument, what, v)
	}
	return nil
}

// checkRef rejects a git ref that checkArg rejects, or that holds ".." or a
// character git forbids in ref names.
func checkRef(ref string) error {
	if err := checkArg("ref", ref); err != nil {
		return err
	}
	if strings.Contains(ref, "..") || strings.ContainsAny(ref, `:+*?[\^~`) {
		return fmt.Errorf("%w: ref %q", domain.ErrInvalidArgument, ref)
	}
	return nil
}

// checkPluginID requires a Codex plugin ID, <plugin>@<marketplace>, with
// both parts non-empty and fit for the CLI, and returns the marketplace.
func checkPluginID(id string) (string, error) {
	if err := checkArg("plugin id", id); err != nil {
		return "", err
	}
	name, mkt := shared.SplitPluginID(id)
	if name == "" || mkt == "" || checkArg("marketplace", mkt) != nil {
		return "", fmt.Errorf("%w: plugin id %q: want <plugin>@<marketplace>", domain.ErrInvalidArgument, id)
	}
	return mkt, nil
}

// Add registers a marketplace: `codex plugin marketplace add [--ref=<ref>]
// -- <source>`.
func (p marketplacePort) Add(ctx context.Context, src domain.MarketplaceSource) (domain.OpResult, error) {
	if err := src.Validate(); err != nil {
		return domain.OpResult{}, err
	}
	arg := shared.SourceArg(src)
	check := func(v string) error { return checkArg("marketplace source", v) }
	if src.Type == domain.SourceLocal {
		check = checkLocalPath
	}
	if err := check(arg); err != nil {
		return domain.OpResult{}, err
	}
	args := []string{"plugin", "marketplace", "add"}
	if src.Ref != "" {
		if err := checkRef(src.Ref); err != nil {
			return domain.OpResult{}, err
		}
		args = append(args, "--ref="+src.Ref)
	}
	return p.codex(ctx, append(args, "--", arg)...)
}

// Remove unregisters a marketplace.
func (p marketplacePort) Remove(ctx context.Context, name string) (domain.OpResult, error) {
	if err := checkArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.codex(ctx, "plugin", "marketplace", "remove", "--", name)
}

// Update refreshes one git marketplace's snapshot.
func (p marketplacePort) Update(ctx context.Context, name string) (domain.OpResult, error) {
	if err := checkArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.codex(ctx, "plugin", "marketplace", "upgrade", "--", name)
}

// Install installs a plugin: `codex plugin add -- <id>`.
func (p pluginPort) Install(ctx context.Context, id string) (domain.OpResult, error) {
	if _, err := checkPluginID(id); err != nil {
		return domain.OpResult{}, err
	}
	return p.codex(ctx, "plugin", "add", "--", id)
}

// Uninstall removes a plugin: `codex plugin remove -- <id>`.
func (p pluginPort) Uninstall(ctx context.Context, id string) (domain.OpResult, error) {
	if _, err := checkPluginID(id); err != nil {
		return domain.OpResult{}, err
	}
	return p.codex(ctx, "plugin", "remove", "--", id)
}

// SetEnabled sets enabled in the plugin's [plugins."<id>"] table; only that
// line changes. A plugin without a table is not installed, and none is
// created for it.
func (p pluginPort) SetEnabled(_ context.Context, id string, enabled bool) (domain.OpResult, error) {
	if _, err := checkPluginID(id); err != nil {
		return domain.OpResult{}, err
	}
	return p.editConfig(false, func(d *tomledit.Doc) error {
		var cfg struct {
			Plugins map[string]any `toml:"plugins"`
		}
		if err := p.decode(d, &cfg); err != nil {
			return err
		}
		if _, ok := cfg.Plugins[id]; !ok {
			return fmt.Errorf("%w: plugin %q is not installed (no table in %s)", domain.ErrNotFound, id, p.configPath())
		}
		return d.SetKey([]string{"plugins", id}, "enabled", enabled)
	})
}

// Update updates a plugin. Codex has no plugin update command: this
// upgrades the plugin's marketplace, then adds the plugin again. A failed
// upgrade stops there. The result carries both commands.
func (p pluginPort) Update(ctx context.Context, id string) (domain.OpResult, error) {
	mkt, err := checkPluginID(id)
	if err != nil {
		return domain.OpResult{}, err
	}
	out, err := p.codex(ctx, "plugin", "marketplace", "upgrade", "--", mkt)
	if err != nil {
		return out, err
	}
	res, err := p.codex(ctx, "plugin", "add", "--", id)
	out.Commands = append(out.Commands, res.Commands...)
	out.Output = domain.TailOutput(out.Output + res.Output)
	return out, err
}

// readOnlyError explains why a read-only skill cannot change.
func readOnlyError(s domain.Skill) error {
	if s.Origin == domain.OriginSystem {
		return fmt.Errorf("%w: skill %q is built into codex", domain.ErrReadOnly, s.Name)
	}
	return fmt.Errorf("%w: skill %q comes from plugin %s; update plugin %s instead", domain.ErrReadOnly, s.Name, s.PluginID, s.PluginID)
}

// Delete deletes a user or shared-installer skill from <ConfigDir>/skills
// (a symlink loses only the link). Built-in (.system) and plugin skills are
// read-only.
func (p skillPort) Delete(_ context.Context, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := p.findSkill(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	if s.ReadOnly {
		return domain.OpResult{}, readOnlyError(s)
	}
	return shared.DeleteSkill(p.skillsDir(), name)
}

// Update updates a shared-installer skill with the skills CLI. Built-in and
// plugin skills change only with codex or their plugin, and a user skill
// has no source.
func (p skillPort) Update(ctx context.Context, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := p.findSkill(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	switch {
	case s.Origin == domain.OriginShared:
		return shared.UpdateSharedSkill(ctx, p.o, name)
	case s.ReadOnly:
		return domain.OpResult{}, readOnlyError(s)
	default:
		return domain.OpResult{}, fmt.Errorf("%w: skill %q has no source to update from", domain.ErrNotSupported, name)
	}
}

// editConfig edits config.toml in place. With create, a missing file is
// created; without, it gives domain.ErrNotFound. The result names the file;
// it never carries the content.
func (a *Adapter) editConfig(create bool, fn func(d *tomledit.Doc) error) (domain.OpResult, error) {
	var opts fsx.EditOptions
	if create {
		opts.CreateIfMissing = []byte{}
	}
	if err := shared.EditTOML(a.configPath(), opts, fn); err != nil {
		if !create && errors.Is(err, fs.ErrNotExist) {
			return domain.OpResult{}, fmt.Errorf("%w: %s does not exist", domain.ErrNotFound, a.configPath())
		}
		return domain.OpResult{}, err
	}
	return domain.OpResult{File: a.configPath(), RestartHint: true}, nil
}

// decode decodes the document being edited into v, so that checks see the
// same snapshot the edit applies to.
func (a *Adapter) decode(d *tomledit.Doc, v any) error {
	b, err := d.Bytes()
	if err == nil {
		err = toml.Unmarshal(b, v)
	}
	if err != nil {
		return &fsx.ParseError{Path: a.configPath(), Err: err}
	}
	return nil
}

// serverIn returns server name as the document being edited defines it; ok
// is false when there is none.
func (a *Adapter) serverIn(d *tomledit.Doc, name string) (s domain.MCPServer, ok bool, err error) {
	var cfg mcpSection
	if err := a.decode(d, &cfg); err != nil {
		return domain.MCPServer{}, false, err
	}
	raw, ok := cfg.MCPServers[name]
	if !ok {
		return domain.MCPServer{}, false, nil
	}
	return mcpFromTOML(name, raw), true, nil
}

func mcpTable(name string) []string { return []string{"mcp_servers", name} }

// checkServer validates a server before it is written. A masked secret
// fails here: the service merges stored secrets in before calling the
// port. Codex speaks stdio and streamable HTTP only. An env or header value
// TOML cannot hold is refused by its key, never its value.
func checkServer(s domain.MCPServer) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if s.Transport != domain.TransportStdio && s.Transport != domain.TransportHTTP {
		return fmt.Errorf("%w: mcp server %q: codex has no %s transport", domain.ErrNotSupported, s.Name, s.Transport)
	}
	for what, m := range map[string]map[string]string{"env": s.Env, "header": s.Headers} {
		for k, v := range m {
			if !utf8.ValidString(k) || !utf8.ValidString(v) {
				return fmt.Errorf("%w: mcp server %q: %s %q is not valid UTF-8", domain.ErrInvalidArgument, s.Name, what, k)
			}
		}
	}
	return nil
}

// serverTable is s as its [mcp_servers.<name>] table, the inverse of
// mcpFromTOML: Extra, with the typed fields over it and empty ones left
// out. Env and Headers become the env and http_headers subtables (or stay
// inline where the table already writes them inline).
func serverTable(s domain.MCPServer) map[string]any {
	out := maps.Clone(s.Extra)
	if out == nil {
		out = map[string]any{}
	}
	if s.Command != "" {
		out["command"] = s.Command
	}
	if len(s.Args) > 0 {
		out["args"] = slices.Clone(s.Args)
	}
	if len(s.Env) > 0 {
		out["env"] = maps.Clone(s.Env)
	}
	if s.URL != "" {
		out["url"] = s.URL
	}
	if len(s.Headers) > 0 {
		out["http_headers"] = maps.Clone(s.Headers)
	}
	if s.Enabled != nil {
		out["enabled"] = *s.Enabled
	}
	return out
}

// editExtra is the Extra a write puts in the table: exactly next's keys, so
// a key next leaves out is removed. A key whose value equals the stored one
// as JSON sees it keeps the stored value, so a client that sends back 30.0
// for a stored integer 30 leaves that line as it is; any other value goes
// through tomlValue.
func editExtra(next, stored map[string]any) map[string]any {
	if len(next) == 0 {
		return nil
	}
	out := make(map[string]any, len(next))
	for k, v := range next {
		if old, ok := stored[k]; ok && sameJSON(old, v) {
			out[k] = old
			continue
		}
		out[k] = tomlValue(v)
	}
	return out
}

// tomlValue writes a whole-number float64, which is how JSON numbers
// decode, as an int64, in nested arrays and tables too: Codex reads keys
// such as startup_timeout_sec as integers. Other values are kept as they
// are.
func tomlValue(v any) any {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && x >= -(1<<63) && x < 1<<63 {
			return int64(x)
		}
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = tomlValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = tomlValue(e)
		}
		return out
	}
	return v
}

func sameJSON(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// Add writes a new [mcp_servers.<name>] table at the end of config.toml,
// creating the file if needed; nothing else in it changes. The name must
// also be fit for `codex mcp remove`.
func (p mcpPort) Add(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkArg("mcp server name", s.Name); err != nil {
		return domain.OpResult{}, err
	}
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	return p.editConfig(true, func(d *tomledit.Doc) error {
		if _, ok, err := p.serverIn(d, s.Name); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("%w: mcp server %q already exists in %s", domain.ErrConflict, s.Name, p.configPath())
		}
		next := s
		next.Extra = editExtra(s.Extra, nil)
		return d.ReplaceTable(mcpTable(s.Name), serverTable(next))
	})
}

// Update replaces a server's table with s, with the smallest change: lines
// whose value is unchanged stay byte for byte, and keys s does not have,
// Extra keys included, are removed (see editExtra). Only the enabled flag
// is kept when s.Enabled is nil.
func (p mcpPort) Update(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	return p.editConfig(false, func(d *tomledit.Doc) error {
		cur, ok, err := p.serverIn(d, s.Name)
		if err != nil {
			return err
		}
		if !ok {
			return p.mcpNotFound(s.Name)
		}
		next := s
		next.Extra = editExtra(s.Extra, cur.Extra)
		if next.Enabled == nil {
			next.Enabled = cur.Enabled
		}
		return d.ReplaceTable(mcpTable(s.Name), serverTable(next))
	})
}

// Remove removes a server: `codex mcp remove -- <name>`. Its env and header
// values are masked in whatever the CLI prints.
func (p mcpPort) Remove(ctx context.Context, name string) (domain.OpResult, error) {
	if err := checkArg("mcp server name", name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := p.getMCP(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.codex(ctx, "mcp", "remove", "--", name)
	return redact(res, err, secretsOf(s))
}

// SetEnabled sets enabled in the server's table; only that line changes (or
// is added).
func (p mcpPort) SetEnabled(_ context.Context, name string, enabled bool) (domain.OpResult, error) {
	if name == "" {
		return domain.OpResult{}, fmt.Errorf("%w: mcp server name is empty", domain.ErrInvalidArgument)
	}
	return p.editConfig(false, func(d *tomledit.Doc) error {
		if _, ok, err := p.serverIn(d, name); err != nil {
			return err
		} else if !ok {
			return p.mcpNotFound(name)
		}
		return d.SetKey(mcpTable(name), "enabled", enabled)
	})
}

// secretsOf lists a server's env and header values, longest first so that
// redact masks a secret before any shorter one inside it.
func secretsOf(s domain.MCPServer) []string {
	var out []string
	for _, m := range []map[string]string{s.Env, s.Headers} {
		for _, v := range m {
			if v != "" {
				out = append(out, v)
			}
		}
	}
	slices.SortFunc(out, func(x, y string) int { return cmp.Compare(len(y), len(x)) })
	return out
}

// redact masks each secret in what shared.RunCLI returned: the output and,
// for a failed command, the *domain.CommandError's stderr (a config parse
// error may quote the line). argv never holds a secret.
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
