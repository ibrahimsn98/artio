// Package codex is the Codex tool adapter. It reads Codex's config.toml,
// plugin cache and skills directly. Marketplace changes, plugin installs and
// MCP server removal run the codex CLI; plugin enable/disable and MCP
// add/edit/enable/disable edit config.toml in place, keeping its comments
// and layout.
package codex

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

// homeEnv relocates Codex's config directory.
const homeEnv = "CODEX_HOME"

// chatGPTCodex is where the ChatGPT desktop app ships the codex CLI on macOS;
// it is not on PATH.
const chatGPTCodex = "/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"

// Adapter exposes Codex. It is safe for concurrent use.
type Adapter struct {
	o shared.Options
	// configDir is Codex's config directory (~/.codex).
	configDir string
	// known lists the absolute paths tried for the binary after PATH.
	known []string
}

// New builds the adapter. The config directory is o.ConfigDir, else
// $CODEX_HOME, else <Home>/.codex. With an o.ConfigDir override, every codex
// CLI run gets CODEX_HOME=<that dir>, so the CLI changes the profile artio
// reads; without one, the CLI inherits the environment unchanged.
func New(o shared.Options) *Adapter {
	a := &Adapter{o: o, configDir: o.ConfigDir, known: []string{chatGPTCodex}}
	if a.configDir == "" && o.Getenv != nil {
		a.configDir = o.Getenv(homeEnv)
	}
	if a.configDir == "" {
		a.configDir = filepath.Join(o.Home, ".codex")
	}
	if o.ConfigDir != "" {
		a.o.Env = append(slices.Clone(o.Env), homeEnv+"="+a.configDir)
	}
	return a
}

// ID returns domain.Codex.
func (a *Adapter) ID() domain.ToolID { return domain.Codex }

// Info reports whether Codex is installed (a codex binary or a config
// directory) and what artio can do with it.
func (a *Adapter) Info(ctx context.Context) (domain.Tool, error) {
	bin := a.binary()
	st, err := os.Stat(a.configDir)
	return domain.Tool{
		ID:           domain.Codex,
		Name:         domain.Codex.DisplayName(),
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

// binary resolves the codex executable: the override, PATH, then the
// ChatGPT app bundle.
func (a *Adapter) binary() string {
	return shared.ResolveBinary(a.o, []string{"codex"}, a.known)
}

// parseVersion turns `codex --version` output ("codex-cli 0.178.0-alpha.5")
// into the bare version.
func parseVersion(out string) string {
	f := strings.Fields(out)
	if len(f) == 0 {
		return ""
	}
	return strings.TrimPrefix(f[len(f)-1], "v")
}

func (a *Adapter) configPath() string { return filepath.Join(a.configDir, "config.toml") }
func (a *Adapter) skillsDir() string  { return filepath.Join(a.configDir, "skills") }
func (a *Adapter) cacheDir() string   { return filepath.Join(a.configDir, "plugins", "cache") }

// listed is the capability of reading a resource from Codex's files.
var listed = domain.Capability{Supported: true, Via: domain.ViaFile}

// capabilities is Codex's action table. Each CLI Command shows the argv
// mutator.go runs: options first, then "--", then the user's values. The
// file-backed actions name config.toml.
// gitOnlyNote marks the step of a capability's command that runs only for a
// git marketplace.
const gitOnlyNote = " (Git marketplaces only)"

func (a *Adapter) capabilities() domain.Capabilities {
	cfg := shared.File(a.configPath())
	return domain.Capabilities{
		domain.KindMarketplace: {
			domain.ActList:   listed,
			domain.ActAdd:    shared.CLI("codex plugin marketplace add [--ref=<ref>] -- <source>"),
			domain.ActRemove: shared.CLI("codex plugin marketplace remove -- <name>"),
			domain.ActUpdate: shared.CLI("codex plugin marketplace upgrade -- <name>"),
		},
		domain.KindPlugin: {
			domain.ActList:    listed,
			domain.ActAdd:     shared.CLI("codex plugin add -- <id>"),
			domain.ActRemove:  shared.CLI("codex plugin remove -- <id>"),
			domain.ActEnable:  cfg,
			domain.ActDisable: cfg,
			// Codex has no plugin update command: a git marketplace is
			// upgraded, then the plugin re-added. Codex upgrades no other
			// kind, and reads a local one in place.
			domain.ActUpdate: shared.CLI("codex plugin marketplace upgrade -- <marketplace>" + gitOnlyNote + " && codex plugin add -- <id>"),
		},
		domain.KindSkill: shared.SkillCaps(a.skillsDir()),
		domain.KindMCP: {
			domain.ActList: listed,
			domain.ActView: listed,
			// The codex CLI cannot express headers or extra keys, so add
			// and edit write config.toml.
			domain.ActAdd:     cfg,
			domain.ActEdit:    cfg,
			domain.ActRemove:  shared.CLI("codex mcp remove -- <name>"),
			domain.ActEnable:  cfg,
			domain.ActDisable: cfg,
		},
	}
}
