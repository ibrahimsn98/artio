// Package pi is the Pi tool adapter. Pi has no marketplaces. Its packages
// (artio's plugins) are listed from settings.json and changed with the pi
// CLI; its MCP servers live in mcp.json and are edited directly, except for
// removal, which is a CLI call; its skills are read from skills/.
//
// Pi's documentation, which the CLI syntax, the settings.json shapes and the
// mcp.json fields here follow (Pi is not installed where artio is built, so
// none of it was run against a real binary):
//   - https://docs.pi.dev/latest
//   - https://raw.githubusercontent.com/badlogic/pi-mono/main/packages/coding-agent/docs/packages.md
package pi

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// agentDirEnv relocates Pi's config directory (default ~/.pi/agent).
const agentDirEnv = "PI_CODING_AGENT_DIR"

// Adapter exposes Pi. It is safe for concurrent use.
type Adapter struct {
	o shared.Options
	// configDir is Pi's agent directory (~/.pi/agent).
	configDir string
}

// New builds the adapter. The config directory is o.ConfigDir, else
// $PI_CODING_AGENT_DIR, else <Home>/.pi/agent. With an o.ConfigDir
// override, every pi CLI run gets PI_CODING_AGENT_DIR=<that dir>, so the CLI
// changes the directory artio reads; without one, the CLI inherits the
// environment unchanged.
func New(o shared.Options) *Adapter {
	a := &Adapter{o: o, configDir: o.ConfigDir}
	if a.configDir == "" && o.Getenv != nil {
		a.configDir = o.Getenv(agentDirEnv)
	}
	if a.configDir == "" {
		a.configDir = filepath.Join(o.Home, ".pi", "agent")
	}
	if o.ConfigDir != "" {
		a.o.Env = append(slices.Clone(o.Env), agentDirEnv+"="+a.configDir)
	}
	return a
}

// ID returns domain.Pi.
func (a *Adapter) ID() domain.ToolID { return domain.Pi }

// Info reports whether Pi is installed (a pi binary or a config directory)
// and what artio can do with it.
func (a *Adapter) Info(ctx context.Context) (domain.Tool, error) {
	bin := a.binary()
	st, err := os.Stat(a.configDir)
	return domain.Tool{
		ID:           domain.Pi,
		Name:         domain.Pi.DisplayName(),
		ConfigDir:    a.configDir,
		Binary:       bin,
		Version:      shared.ToolVersion(ctx, a.o, bin, parseVersion),
		Detected:     bin != "" || (err == nil && st.IsDir()),
		Capabilities: a.capabilities(),
	}, nil
}

// Marketplaces returns nil: Pi has no marketplaces.
func (a *Adapter) Marketplaces() port.MarketplacePort { return nil }

// Plugins returns the plugin port.
func (a *Adapter) Plugins() port.PluginPort { return pluginPort{a} }

// Skills returns the skill port.
func (a *Adapter) Skills() port.SkillPort { return skillPort{a} }

// MCP returns the MCP server port.
func (a *Adapter) MCP() port.MCPPort { return mcpPort{a} }

// Updates returns the update-check port.
func (a *Adapter) Updates() port.UpdatePort { return updatePort{a} }

// pluginPort, skillPort, mcpPort and updatePort implement the resource
// ports; their reads live in reader.go, their changes in mutator.go and the
// update check in updates.go.
type (
	pluginPort struct{ *Adapter }
	skillPort  struct{ *Adapter }
	mcpPort    struct{ *Adapter }
	updatePort struct{ *Adapter }
)

// binary resolves the pi executable: the override, PATH, then the usual
// local installers' locations.
func (a *Adapter) binary() string {
	return shared.ResolveBinary(a.o, []string{"pi"}, []string{
		filepath.Join(a.o.Home, ".local", "bin", "pi"),
		filepath.Join(a.o.Home, ".bun", "bin", "pi"),
	})
}

// semverToken matches the first semver-like token of `pi --version` output,
// whose format is not documented.
var semverToken = regexp.MustCompile(`\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?`)

// parseVersion returns the first semver-like token of `pi --version`
// output, or "" when it has none.
func parseVersion(out string) string {
	return semverToken.FindString(out)
}

func (a *Adapter) settingsPath() string { return filepath.Join(a.configDir, "settings.json") }
func (a *Adapter) skillsDir() string    { return filepath.Join(a.configDir, "skills") }
func (a *Adapter) mcpPath() string      { return filepath.Join(a.configDir, "mcp.json") }

// listed is the capability of reading a resource from Pi's files.
var listed = domain.Capability{Supported: true, Via: domain.ViaFile}

// capabilities is Pi's action table. Each CLI Command shows the argv
// mutator.go runs. Pi packages have no enabled flag.
func (a *Adapter) capabilities() domain.Capabilities {
	mcp := shared.File(a.mcpPath())
	return domain.Capabilities{
		domain.KindPlugin: {
			domain.ActList:   listed,
			domain.ActAdd:    shared.CLI("pi install <source>"),
			domain.ActRemove: shared.CLI("pi remove <source>"),
			domain.ActUpdate: shared.CLI("pi update <source>"),
		},
		domain.KindSkill: shared.SkillCaps(a.skillsDir()),
		domain.KindMCP: {
			domain.ActList:    listed,
			domain.ActView:    listed,
			domain.ActAdd:     mcp,
			domain.ActEdit:    mcp,
			domain.ActEnable:  mcp,
			domain.ActDisable: mcp,
			domain.ActRemove:  shared.CLI("pi mcp remove <name>"),
		},
	}
}
