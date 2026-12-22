package claudecode

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// Every change except a skill delete runs the claude CLI. The argv puts the
// options first, then "--" (the CLI stops parsing options there), then the
// user's values, which shared.CheckArg or a domain validator has checked. artio
// never passes -y/--yes: a plugin whose marketplace declares a command to
// accept makes the CLI fail, and that *domain.CommandError is surfaced.

// claude runs `claude <args>` with stdin.
func (a *Adapter) claude(ctx context.Context, stdin string, args ...string) (domain.OpResult, error) {
	return shared.RunCLI(ctx, a.o, a.binary(), args, stdin)
}

// Add registers a marketplace: `claude plugin marketplace add --scope user
// -- <source>[#<ref>]`, the argument built by sourceArg.
func (p marketplacePort) Add(ctx context.Context, src domain.MarketplaceSource) (domain.OpResult, error) {
	arg, err := sourceArg(src)
	if err != nil {
		return domain.OpResult{}, err
	}
	return p.claude(ctx, "", "plugin", "marketplace", "add", "--scope", "user", "--", arg)
}

// sourceArg returns the source argument of `claude plugin marketplace add`:
// the source checked by shared.MarketplaceSourceArg, then "#<ref>" when src
// has a ref, which Claude Code reads as the branch, tag or commit to check
// out. Claude Code takes everything after a "#" in a git address as a ref,
// and drops it from a web address, so a "#" in either, or in the ref, is
// refused. A folder's path is kept whole, "#" and all.
func sourceArg(src domain.MarketplaceSource) (string, error) {
	arg, err := shared.MarketplaceSourceArg(src)
	if err != nil {
		return "", err
	}
	if strings.Contains(src.Value, "#") {
		switch src.Type {
		case domain.SourceGit:
			return "", fmt.Errorf("%w: git address %q holds a \"#\": give a branch, tag or commit as the ref instead", domain.ErrInvalidArgument, src.Value)
		case domain.SourceURL:
			return "", fmt.Errorf("%w: web address %q holds a \"#\": Claude Code drops what follows it, and a marketplace.json address has no branch, tag or commit", domain.ErrInvalidArgument, src.Value)
		}
	}
	if src.Ref == "" {
		return arg, nil
	}
	if err := shared.CheckRef(src.Ref); err != nil {
		return "", err
	}
	if strings.Contains(src.Ref, "#") {
		return "", fmt.Errorf("%w: ref %q holds a \"#\"", domain.ErrInvalidArgument, src.Ref)
	}
	return arg + "#" + src.Ref, nil
}

// Remove unregisters a marketplace.
func (p marketplacePort) Remove(ctx context.Context, name string) (domain.OpResult, error) {
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.claude(ctx, "", "plugin", "marketplace", "remove", "--scope", "user", "--", name)
}

// Update refreshes one marketplace's local copy.
func (p marketplacePort) Update(ctx context.Context, name string) (domain.OpResult, error) {
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	return p.claude(ctx, "", "plugin", "marketplace", "update", "--", name)
}

// plugin runs `claude plugin <verb> --scope user -- <id>`.
func (a *Adapter) plugin(ctx context.Context, verb, id string) (domain.OpResult, error) {
	if err := shared.CheckArg("plugin id", id); err != nil {
		return domain.OpResult{}, err
	}
	return a.claude(ctx, "", "plugin", verb, "--scope", "user", "--", id)
}

// Install installs a plugin at user scope.
func (p pluginPort) Install(ctx context.Context, id string) (domain.OpResult, error) {
	return p.plugin(ctx, "install", id)
}

// Uninstall removes a user-scope plugin.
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

// Update refreshes the plugin's marketplace, then updates the plugin. `claude
// plugin update` refreshes it too, but when that fails it only warns, keeps
// the installed version and exits 0, which would pass for an update. `claude
// plugin marketplace update` fails instead, and stops here. Claude Code does
// not refresh a marketplace again within 30 seconds, so refreshing first
// costs little.
//
// The result carries both commands. An id without a marketplace, which claude
// looks up by name, is only updated.
func (p pluginPort) Update(ctx context.Context, id string) (domain.OpResult, error) {
	if err := shared.CheckArg("plugin id", id); err != nil {
		return domain.OpResult{}, err
	}
	_, mkt := domain.SplitPluginID(id)
	if mkt == "" {
		return p.plugin(ctx, "update", id)
	}
	out, err := marketplacePort(p).Update(ctx, mkt)
	if err != nil {
		return out, err
	}
	res, err := p.plugin(ctx, "update", id)
	shared.AppendResult(&out, res)
	return out, err
}

// Delete deletes a user or shared-installer skill from <ConfigDir>/skills
// (a symlink loses only the link). Plugin skills are read-only.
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

// checkServer validates a server before it reaches the CLI. A masked secret
// fails here: the service merges stored secrets in before calling the port.
func checkServer(s domain.MCPServer) error {
	if err := shared.CheckArg("mcp server name", s.Name); err != nil {
		return err
	}
	return s.Validate()
}

// Add adds a server: `claude mcp add-json --scope user -- <name> -` with the
// server's JSON, secrets included, on stdin and never in argv.
func (p mcpPort) Add(ctx context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	return p.addJSON(ctx, s, secretsOf(s))
}

// Update replaces a server. The CLI has no edit command, so this removes
// it and adds the new config; when that add fails, the original (kept in
// memory, unmasked) is added back and the add's error is returned.
//
// Once started, the three commands ignore cancellation of ctx (each still
// has the CLI timeout): a disconnect or Ctrl-C after the remove would
// otherwise kill the add and keep the restore from starting, losing the
// original server and the secrets held only here. A ctx already done
// changes nothing.
func (p mcpPort) Update(ctx context.Context, s domain.MCPServer) (domain.OpResult, error) {
	if err := checkServer(s); err != nil {
		return domain.OpResult{}, err
	}
	orig, err := p.getMCP(s.Name)
	if err != nil {
		return domain.OpResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.OpResult{}, err
	}
	ctx = context.WithoutCancel(ctx)
	secrets := secretsOf(s, orig)
	var out domain.OpResult
	res, err := p.removeMCP(ctx, s.Name, secrets)
	shared.AppendResult(&out, res)
	if err != nil {
		return out, err
	}
	res, addErr := p.addJSON(ctx, s, secrets)
	shared.AppendResult(&out, res)
	if addErr == nil {
		return out, nil
	}
	res, err = p.addJSON(ctx, orig, secrets)
	shared.AppendResult(&out, res)
	if err != nil {
		return out, fmt.Errorf("%w (restoring the previous %q also failed: %v)", addErr, s.Name, err) //nolint:errorlint // the add error is the one to match
	}
	return out, fmt.Errorf("%w (the previous %q was restored)", addErr, s.Name)
}

// Remove removes a server.
func (p mcpPort) Remove(ctx context.Context, name string) (domain.OpResult, error) {
	if err := shared.CheckArg("mcp server name", name); err != nil {
		return domain.OpResult{}, err
	}
	var secrets []string
	if s, err := p.getMCP(name); err == nil { // best effort: the CLI reports a missing server
		secrets = secretsOf(s)
	}
	return p.removeMCP(ctx, name, secrets)
}

// SetEnabled is unsupported: Claude Code has no MCP enabled flag, and
// disabling is never emulated by removing the entry.
func (mcpPort) SetEnabled(context.Context, string, bool) (domain.OpResult, error) {
	return domain.OpResult{}, fmt.Errorf("%w: claude code mcp servers have no enabled flag", domain.ErrNotSupported)
}

// addJSON runs `claude mcp add-json --scope user -- <name> -` with s's JSON
// on stdin.
func (a *Adapter) addJSON(ctx context.Context, s domain.MCPServer, secrets []string) (domain.OpResult, error) {
	b, err := json.Marshal(shared.MCPToClaudeJSON(s))
	if err != nil {
		return domain.OpResult{}, fmt.Errorf("encode mcp server %q: %w", s.Name, err)
	}
	res, err := a.claude(ctx, string(b), "mcp", "add-json", "--scope", "user", "--", s.Name, "-")
	return shared.Redact(res, err, secrets)
}

// removeMCP runs `claude mcp remove --scope user -- <name>`.
func (a *Adapter) removeMCP(ctx context.Context, name string, secrets []string) (domain.OpResult, error) {
	res, err := a.claude(ctx, "", "mcp", "remove", "--scope", "user", "--", name)
	return shared.Redact(res, err, secrets)
}

// secretsOf lists the servers' env and header values, longest first so that
// shared.Redact masks a secret before any shorter one inside it.
func secretsOf(servers ...domain.MCPServer) []string {
	var out []string
	for _, s := range servers {
		for _, m := range []map[string]string{s.Env, s.Headers} {
			for _, v := range m {
				if v != "" {
					out = append(out, v)
				}
			}
		}
	}
	slices.SortFunc(out, func(x, y string) int { return cmp.Compare(len(y), len(x)) })
	return out
}
