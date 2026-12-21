package codex

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"slices"
	"strings"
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
// shared.CheckArg, checkRef, checkPluginID or a domain validator has checked
// too.
// artio never passes -c/--config, --enable/--disable or --sparse, and codex
// has no --yes. Plugin enable/disable and MCP add, edit, enable and disable
// edit config.toml in place with tomledit; Codex keeps no lock file beside
// it.

// codex runs `codex <args>` with empty stdin.
func (a *Adapter) codex(ctx context.Context, args ...string) (domain.OpResult, error) {
	return shared.RunCLI(ctx, a.o, a.binary(), args, "")
}

// checkRef rejects a git ref that shared.CheckArg rejects, or that holds
// ".." or a character git forbids in ref names.
func checkRef(ref string) error {
	if err := shared.CheckArg("ref", ref); err != nil {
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
	if err := shared.CheckArg("plugin id", id); err != nil {
		return "", err
	}
	name, mkt := domain.SplitPluginID(id)
	if name == "" || mkt == "" || shared.CheckArg("marketplace", mkt) != nil {
		return "", fmt.Errorf("%w: plugin id %q: want <plugin>@<marketplace>", domain.ErrInvalidArgument, id)
	}
	return mkt, nil
}

// Add registers a marketplace: `codex plugin marketplace add [--ref=<ref>]
// -- <source>`.
func (p marketplacePort) Add(ctx context.Context, src domain.MarketplaceSource) (domain.OpResult, error) {
	arg, err := shared.MarketplaceSourceArg(src)
	if err != nil {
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
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.codex(ctx, "plugin", "marketplace", "remove", "--", name)
}

// Update refreshes one git marketplace's snapshot.
func (p marketplacePort) Update(ctx context.Context, name string) (domain.OpResult, error) {
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.codex(ctx, "plugin", "marketplace", "upgrade", "--", name)
}

// SetSource is not supported: whether `codex plugin marketplace remove`
// keeps the marketplace's plugins installed has not been checked, and a
// remove that uninstalls them would lose their data.
func (p marketplacePort) SetSource(context.Context, string, domain.MarketplaceSource) (domain.OpResult, error) {
	return domain.OpResult{}, fmt.Errorf("%w: changing a marketplace's source", domain.ErrNotSupported)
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

// remoteOnly explains why a plugin Codex installed from the user's ChatGPT
// account is not updated, enabled or disabled.
func remoteOnly(id string) error {
	return fmt.Errorf("%w: plugin %q comes from your ChatGPT account, which Codex installs it from; it can only be uninstalled", domain.ErrNotSupported, id)
}

// checkNotRemote refuses a plugin from the user's ChatGPT account.
func (a *Adapter) checkNotRemote(id, mkt string) error {
	if name, _ := domain.SplitPluginID(id); a.isRemote(mkt, name) {
		return remoteOnly(id)
	}
	return nil
}

// SetEnabled sets enabled in the plugin's [plugins."<id>"] table; only that
// line changes. A plugin without a table is not installed, and none is
// created for it. A plugin from the user's ChatGPT account is refused.
func (p pluginPort) SetEnabled(_ context.Context, id string, enabled bool) (domain.OpResult, error) {
	mkt, err := checkPluginID(id)
	if err != nil {
		return domain.OpResult{}, err
	}
	if err := p.checkNotRemote(id, mkt); err != nil {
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
// upgrade stops there. The result carries both commands. A local
// marketplace is not upgraded: Codex upgrades only git ones and reads a
// local one in place, so its plugin is only added again. One artio cannot
// tell is local (not configured, say) is upgraded, for codex to decide. A
// plugin from the user's ChatGPT account is refused.
func (p pluginPort) Update(ctx context.Context, id string) (domain.OpResult, error) {
	mkt, err := checkPluginID(id)
	if err != nil {
		return domain.OpResult{}, err
	}
	if err := p.checkNotRemote(id, mkt); err != nil {
		return domain.OpResult{}, err
	}
	mkts, err := p.listMarketplaces()
	if err != nil {
		return domain.OpResult{}, err
	}
	if slices.ContainsFunc(mkts, func(m domain.Marketplace) bool { return m.Name == mkt && m.Source.Type == domain.SourceLocal }) {
		return p.codex(ctx, "plugin", "add", "--", id)
	}
	out, err := p.codex(ctx, "plugin", "marketplace", "upgrade", "--", mkt)
	if err != nil {
		return out, err
	}
	res, err := p.codex(ctx, "plugin", "add", "--", id)
	shared.AppendResult(&out, res)
	return out, err
}

// readOnlyError explains why a read-only skill cannot change.
func (a *Adapter) readOnlyError(s domain.Skill) error {
	if s.Origin == domain.OriginSystem {
		return fmt.Errorf("%w: skill %q is built into codex", domain.ErrReadOnly, s.Name)
	}
	if name, mkt := domain.SplitPluginID(s.PluginID); a.isRemote(mkt, name) {
		return fmt.Errorf("%w: skill %q comes from plugin %s, which Codex installs from your ChatGPT account", domain.ErrReadOnly, s.Name, s.PluginID)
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
	s, err := shared.FindSkill(p.listSkills, name)
	if err != nil {
		return domain.OpResult{}, err
	}
	if s.ReadOnly {
		return domain.OpResult{}, p.readOnlyError(s)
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
	s, err := shared.FindSkill(p.listSkills, name)
	if err != nil {
		return domain.OpResult{}, err
	}
	switch {
	case s.Origin == domain.OriginShared:
		return shared.UpdateSharedSkill(ctx, p.o, name)
	case s.ReadOnly:
		return domain.OpResult{}, p.readOnlyError(s)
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
		if old, ok := stored[k]; ok && shared.SameJSON(old, v) {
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

// Add writes a new [mcp_servers.<name>] table at the end of config.toml,
// creating the file if needed; nothing else in it changes. The name must
// also be fit for `codex mcp remove`.
func (p mcpPort) Add(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := shared.CheckArg("mcp server name", s.Name); err != nil {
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
	if err := shared.CheckArg("mcp server name", name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := p.getMCP(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.codex(ctx, "mcp", "remove", "--", name)
	return shared.Redact(res, err, secretsOf(s))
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
// shared.Redact masks a secret before any shorter one inside it.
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
