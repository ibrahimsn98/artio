// Package claudecode is the Claude Code tool adapter. It reads Claude Code's
// files directly and makes every change, except deleting a skill, through
// the claude CLI.
package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// configDirEnv relocates Claude Code's config directory and .claude.json.
const configDirEnv = "CLAUDE_CONFIG_DIR"

// Adapter exposes Claude Code. It is safe for concurrent use.
type Adapter struct {
	o shared.Options
	// configDir is Claude Code's config directory (~/.claude).
	configDir string
	// claudeJSON is the file holding user-scope MCP servers (~/.claude.json).
	claudeJSON string
}

// New builds the adapter. The config directory is o.ConfigDir, else
// $CLAUDE_CONFIG_DIR, else <Home>/.claude. .claude.json lives in the config
// directory when either is set, and in Home otherwise. With an o.ConfigDir
// override, every claude CLI run gets CLAUDE_CONFIG_DIR=<that dir>, so the
// CLI changes the profile artio reads; without one, the CLI inherits the
// environment unchanged.
func New(o shared.Options) *Adapter {
	env := ""
	if o.Getenv != nil {
		env = o.Getenv(configDirEnv)
	}
	a := &Adapter{o: o, configDir: o.ConfigDir}
	if a.configDir == "" {
		a.configDir = env
	}
	if a.configDir == "" {
		a.configDir = filepath.Join(o.Home, ".claude")
	}
	a.claudeJSON = filepath.Join(o.Home, ".claude.json")
	if o.ConfigDir != "" || env != "" {
		a.claudeJSON = filepath.Join(a.configDir, ".claude.json")
	}
	if o.ConfigDir != "" {
		a.o.Env = append(slices.Clone(o.Env), configDirEnv+"="+a.configDir)
	}
	return a
}

// ID returns domain.ClaudeCode.
func (a *Adapter) ID() domain.ToolID { return domain.ClaudeCode }

// Info reports whether Claude Code is installed (a claude binary or a
// config directory) and what artio can do with it.
func (a *Adapter) Info(ctx context.Context) (domain.Tool, error) {
	bin := a.binary()
	st, err := os.Stat(a.configDir)
	return domain.Tool{
		ID:           domain.ClaudeCode,
		Name:         domain.ClaudeCode.DisplayName(),
		ConfigDir:    a.configDir,
		Binary:       bin,
		Version:      shared.ToolVersion(ctx, a.o, bin, parseVersion),
		Detected:     bin != "" || (err == nil && st.IsDir()),
		Capabilities: a.capabilities(),
	}, nil
}

// Marketplaces returns the marketplace port.
func (a *Adapter) Marketplaces() port.MarketplacePort { return marketplacePort{a} }

// Plugins returns the plugin port.
func (a *Adapter) Plugins() port.PluginPort { return pluginPort{a} }

// Skills returns the skill port.
func (a *Adapter) Skills() port.SkillPort { return skillPort{a} }

// MCP returns the MCP server port.
func (a *Adapter) MCP() port.MCPPort { return mcpPort{a} }

// Updates returns the update-check port.
func (a *Adapter) Updates() port.UpdatePort { return updatePort{a} }

// marketplacePort, pluginPort, skillPort, mcpPort and updatePort implement
// the resource ports; their reads live in reader.go, their changes in
// mutator.go and the update check in updates.go.
type (
	marketplacePort struct{ *Adapter }
	pluginPort      struct{ *Adapter }
	skillPort       struct{ *Adapter }
	mcpPort         struct{ *Adapter }
	updatePort      struct{ *Adapter }
)

// binary resolves the claude executable: the override, PATH, then the
// native and legacy local installers' locations.
func (a *Adapter) binary() string {
	return shared.ResolveBinary(a.o, []string{"claude"}, []string{
		filepath.Join(a.o.Home, ".local", "bin", "claude"),
		filepath.Join(a.o.Home, ".claude", "local", "claude"),
	})
}

// parseVersion turns `claude --version` output ("2.1.348 (Claude Code)")
// into the bare version.
func parseVersion(out string) string {
	if f := strings.Fields(out); len(f) > 0 {
		return f[0]
	}
	return ""
}

// skillsDir is where user (and shared-installer) skills live.
func (a *Adapter) skillsDir() string { return filepath.Join(a.configDir, "skills") }

// listed is the capability of reading a resource from Claude Code's files.
var listed = domain.Capability{Supported: true, Via: domain.ViaFile}

// capabilities is Claude Code's action table. Each Command shows the argv
// mutator.go runs: options first, then "--", then the user's values.
func (a *Adapter) capabilities() domain.Capabilities {
	const mcpAdd = "claude mcp add-json --scope user -- <name> -"
	const mcpRemove = "claude mcp remove --scope user -- <name>"
	return domain.Capabilities{
		domain.KindMarketplace: {
			domain.ActList: listed,
			domain.ActAdd:  shared.CLI("claude plugin marketplace add --scope user -- <source>[#<ref>]"),
			// SetSource drops the marketplace's settings entry, then adds it.
			domain.ActEdit:   shared.CLIEditing("claude plugin marketplace add --scope user -- <source>[#<ref>]", a.settingsPath()),
			domain.ActRemove: shared.CLI("claude plugin marketplace remove --scope user -- <name>"),
			domain.ActUpdate: shared.CLI("claude plugin marketplace update -- <name>"),
		},
		domain.KindPlugin: {
			domain.ActList:    listed,
			domain.ActAdd:     shared.CLI("claude plugin install --scope user -- <id>"),
			domain.ActRemove:  shared.CLI("claude plugin uninstall --scope user -- <id>"),
			domain.ActEnable:  shared.CLI("claude plugin enable --scope user -- <id>"),
			domain.ActDisable: shared.CLI("claude plugin disable --scope user -- <id>"),
			domain.ActUpdate:  shared.CLI("claude plugin marketplace update -- <marketplace> && claude plugin update --scope user -- <id>"),
		},
		domain.KindSkill: shared.SkillCaps(a.skillsDir()),
		domain.KindMCP: {
			domain.ActList:   listed,
			domain.ActView:   listed,
			domain.ActAdd:    shared.CLI(mcpAdd),
			domain.ActEdit:   shared.CLI(mcpRemove + " && " + mcpAdd),
			domain.ActRemove: shared.CLI(mcpRemove),
			// Claude Code has no enabled flag for MCP servers, and disabling
			// is never emulated by removing the entry.
			domain.ActEnable:  {},
			domain.ActDisable: {},
		},
	}
}
