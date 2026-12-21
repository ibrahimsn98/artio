package omp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

// Marketplace and plugin changes run the omp CLI, MCP changes edit
// agent/mcp.json, and a skill delete removes its directory. The omp CLI's
// argument parser is not known to accept "--", so the argv has none: every
// user value goes through shared.CheckArg (or a domain validator) first, which
// refuses what could be read as an option. artio never passes
// --yes/-y, --force, --set or --enable/--disable.

// omp runs `omp <args>`. With a config directory override it refuses: the CLI
// would change ~/.omp, not the directory artio reads.
func (a *Adapter) omp(ctx context.Context, args ...string) (domain.OpResult, error) {
	if a.cliBlocked {
		return domain.OpResult{}, fmt.Errorf("%w: omp CLI cannot target an overridden config dir (%s)", domain.ErrNotSupported, a.configDir)
	}
	return shared.RunCLI(ctx, a.o, a.binary(), args, "")
}

// Add registers a marketplace: `omp plugin marketplace add <source>`, the
// source checked by shared.MarketplaceSourceArg (never option-like, so the
// missing "--" is safe). The CLI is given no ref, so a source with one is
// refused rather than added at its default branch.
func (p marketplacePort) Add(ctx context.Context, src domain.MarketplaceSource) (domain.OpResult, error) {
	arg, err := shared.MarketplaceSourceArg(src)
	if err != nil {
		return domain.OpResult{}, err
	}
	if src.Ref != "" {
		return domain.OpResult{}, fmt.Errorf("%w: adding a marketplace at ref %q", domain.ErrNotSupported, src.Ref)
	}
	return p.omp(ctx, "plugin", "marketplace", "add", arg)
}

// Remove unregisters a marketplace.
func (p marketplacePort) Remove(ctx context.Context, name string) (domain.OpResult, error) {
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.omp(ctx, "plugin", "marketplace", "remove", name)
}

// Update refreshes one marketplace's local copy.
func (p marketplacePort) Update(ctx context.Context, name string) (domain.OpResult, error) {
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.omp(ctx, "plugin", "marketplace", "update", name)
}

// SetSource moves a marketplace to src: `omp plugin marketplace remove
// <name>`, then `omp plugin marketplace add <source>`. OMP refuses to add a
// name it already has, and its remove keeps the plugins installed from the
// marketplace. If the add fails, the old source is added back, so the
// marketplace is never left out; that needs an old source the CLI can take.
func (p marketplacePort) SetSource(ctx context.Context, name string, src domain.MarketplaceSource) (domain.OpResult, error) {
	if p.cliBlocked {
		return domain.OpResult{}, fmt.Errorf("%w: omp CLI cannot target an overridden config dir (%s)", domain.ErrNotSupported, p.configDir)
	}
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	arg, err := shared.MarketplaceSourceArg(src)
	if err != nil {
		return domain.OpResult{}, err
	}
	if src.Ref != "" {
		return domain.OpResult{}, fmt.Errorf("%w: moving a marketplace to ref %q", domain.ErrNotSupported, src.Ref)
	}
	cur, err := shared.FindMarketplace(p.listMarketplaces, name)
	if err != nil {
		return domain.OpResult{}, err
	}
	oldArg, err := shared.MarketplaceSourceArg(cur.Source)
	if err != nil || cur.Source.Ref != "" {
		return domain.OpResult{}, fmt.Errorf("%w: marketplace %q: its current source (%s) could not be added back if the move failed",
			domain.ErrNotSupported, name, describeSource(cur.Source))
	}
	if err := shared.CheckMarketplaceName(ctx, p.o, name, src); err != nil {
		return domain.OpResult{}, err
	}

	res, err := p.omp(ctx, "plugin", "marketplace", "remove", name)
	if err != nil {
		return res, err
	}
	added, err := p.omp(ctx, "plugin", "marketplace", "add", arg)
	shared.AppendResult(&res, added)
	if err == nil {
		return res, nil
	}
	back, berr := p.omp(ctx, "plugin", "marketplace", "add", oldArg)
	shared.AppendResult(&res, back)
	if berr != nil {
		return res, errors.Join(err, fmt.Errorf("add %s back: %w; to restore it, run: omp plugin marketplace add %s", name, berr, oldArg))
	}
	return res, fmt.Errorf("%w (its old source was added back)", err)
}

// describeSource names a source for an error message.
func describeSource(s domain.MarketplaceSource) string {
	switch {
	case s.Value == "":
		return "unknown"
	case s.Ref != "":
		return s.Value + " at ref " + s.Ref
	}
	return s.Value
}

// plugin runs `omp plugin <verb> <id>`. The target is the full plugin ID
// ("name@marketplace", or the npm package name): omp checks it against the
// installed full IDs to tell marketplace plugins from npm packages.
func (a *Adapter) plugin(ctx context.Context, verb, id string) (domain.OpResult, error) {
	if err := shared.CheckArg("plugin id", id); err != nil {
		return domain.OpResult{}, err
	}
	return a.omp(ctx, "plugin", verb, id)
}

// Install installs a plugin.
func (p pluginPort) Install(ctx context.Context, id string) (domain.OpResult, error) {
	return p.plugin(ctx, "install", id)
}

// Uninstall removes a plugin.
func (p pluginPort) Uninstall(ctx context.Context, id string) (domain.OpResult, error) {
	return p.plugin(ctx, "uninstall", id)
}

// SetEnabled enables or disables a plugin.
func (p pluginPort) SetEnabled(ctx context.Context, id string, enabled bool) (domain.OpResult, error) {
	if enabled {
		return p.plugin(ctx, "enable", id)
	}
	return p.plugin(ctx, "disable", id)
}

// Update refreshes the plugin's marketplace, then upgrades the plugin. `omp
// plugin upgrade` never refreshes it: it installs the version in the local
// copy again, however old, and exits 0. A failed refresh stops there. The
// result carries both commands. An npm plugin has no marketplace: omp
// upgrades it from the registry.
func (p pluginPort) Update(ctx context.Context, id string) (domain.OpResult, error) {
	if err := shared.CheckArg("plugin id", id); err != nil {
		return domain.OpResult{}, err
	}
	_, mkt := domain.SplitPluginID(id)
	if mkt == "" {
		return p.plugin(ctx, "upgrade", id)
	}
	out, err := marketplacePort(p).Update(ctx, mkt)
	if err != nil {
		return out, err
	}
	res, err := p.plugin(ctx, "upgrade", id)
	shared.AppendResult(&out, res)
	return out, err
}

// Delete deletes a skill from <ConfigDir>/agent/skills (a symlink loses only
// the link). Plugin skills are read-only.
func (p skillPort) Delete(_ context.Context, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := shared.FindSkill(p.listSkills, name)
	if err != nil {
		return domain.OpResult{}, err
	}
	if s.ReadOnly {
		return domain.OpResult{}, fmt.Errorf("%w: skill %q comes from plugin %s", domain.ErrReadOnly, name, s.PluginID)
	}
	return shared.DeleteSkill(p.skillsDir(), name)
}

// Update updates a shared-installer skill with the skills CLI. A plugin
// skill changes only with its plugin, and a user skill has no source.
func (p skillPort) Update(ctx context.Context, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	s, err := shared.FindSkill(p.listSkills, name)
	if err != nil {
		return domain.OpResult{}, err
	}
	switch s.Origin {
	case domain.OriginShared:
		return shared.UpdateSharedSkill(ctx, p.o, name)
	case domain.OriginPlugin:
		return domain.OpResult{}, fmt.Errorf("%w: skill %q comes from plugin %s; update plugin %s instead",
			domain.ErrReadOnly, name, s.PluginID, s.PluginID)
	default:
		return domain.OpResult{}, fmt.Errorf("%w: skill %q has no source to update from", domain.ErrNotSupported, name)
	}
}

// editMCP edits agent/mcp.json under its lock file. With create, a missing
// file is created holding an empty mcpServers object. The result names the
// file; it never carries the server's content.
func (a *Adapter) editMCP(create bool, fn func(d *jsonedit.Doc) error) (domain.OpResult, error) {
	opts := fsx.EditOptions{LockPath: a.mcpPath() + ".lock"}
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

// present reports whether server name is in d.
func present(d *jsonedit.Doc, name string) (bool, error) {
	var cur any
	return d.Get(mcpPointer(name), &cur)
}

// Add adds a server to mcpServers. A masked secret fails Validate: the
// service merges stored secrets in before calling the port.
func (p mcpPort) Add(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := s.Validate(); err != nil {
		return domain.OpResult{}, err
	}
	return p.editMCP(true, func(d *jsonedit.Doc) error {
		if ok, err := present(d, s.Name); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("%w: mcp server %q already exists in %s", domain.ErrConflict, s.Name, p.mcpPath())
		}
		return d.Set(mcpPointer(s.Name), shared.MCPToClaudeJSON(s))
	})
}

// Update replaces a server's config with s, the whole server including the
// keys artio does not model (Extra), member by member (see
// shared.UpdateMembers): keys s does not have are removed, unchanged
// members keep their bytes, place and comments, and new ones are appended.
// A server without a "type" gets none while its transport stays the same.
func (p mcpPort) Update(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := s.Validate(); err != nil {
		return domain.OpResult{}, err
	}
	return p.editMCP(false, func(d *jsonedit.Doc) error {
		var cur any
		if ok, err := d.Get(mcpPointer(s.Name), &cur); err != nil {
			return err
		} else if !ok {
			return p.notFound(s.Name)
		}
		stored, _ := cur.(map[string]any) // not an object: replaced whole
		return shared.UpdateMembers(d, []string{"mcpServers", s.Name}, stored, shared.MCPToClaudeObject(s, stored))
	})
}

// Remove removes a server.
func (p mcpPort) Remove(_ context.Context, name string) (domain.OpResult, error) {
	if name == "" {
		return domain.OpResult{}, fmt.Errorf("%w: mcp server name is empty", domain.ErrInvalidArgument)
	}
	return p.editMCP(false, func(d *jsonedit.Doc) error {
		if ok, err := present(d, name); err != nil {
			return err
		} else if !ok {
			return p.notFound(name)
		}
		return d.Remove(mcpPointer(name))
	})
}

func (a *Adapter) notFound(name string) error {
	return fmt.Errorf("%w: mcp server %q in %s", domain.ErrNotFound, name, a.mcpPath())
}

// SetEnabled is unsupported: OMP has no MCP enabled flag, and disabling is
// never emulated by removing the entry.
func (mcpPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, fmt.Errorf("%w: omp mcp servers have no enabled flag", domain.ErrNotSupported)
}
