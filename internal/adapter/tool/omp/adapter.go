// Package omp is the OMP tool adapter. It reads OMP's files directly,
// changes marketplaces and plugins through the omp CLI, and edits
// agent/mcp.json and agent/skills directly.
package omp

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// Adapter exposes OMP. It is safe for concurrent use.
type Adapter struct {
	o shared.Options
	// configDir is OMP's config directory (~/.omp).
	configDir string
	// cliBlocked is true when o.ConfigDir points somewhere other than
	// <Home>/.omp. No omp environment variable that relocates its config
	// root is documented, so the omp CLI would change ~/.omp, not the
	// directory artio reads; CLI-backed changes are refused instead.
	cliBlocked bool
}

// New builds the adapter. The config directory is o.ConfigDir, else
// <Home>/.omp.
func New(o shared.Options) *Adapter {
	def := filepath.Join(o.Home, ".omp")
	a := &Adapter{o: o, configDir: o.ConfigDir}
	if a.configDir == "" {
		a.configDir = def
	}
	a.cliBlocked = filepath.Clean(a.configDir) != filepath.Clean(def)
	return a
}

// ID returns domain.OMP.
func (a *Adapter) ID() domain.ToolID { return domain.OMP }

// Info reports whether OMP is installed (an omp binary or a config
// directory) and what artio can do with it.
func (a *Adapter) Info(ctx context.Context) (domain.Tool, error) {
	bin := a.binary()
	st, err := os.Stat(a.configDir)
	return domain.Tool{
		ID:           domain.OMP,
		Name:         domain.OMP.DisplayName(),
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

// binary resolves the omp executable: the override, PATH, then the usual
// local installers' locations.
func (a *Adapter) binary() string {
	return shared.ResolveBinary(a.o, []string{"omp"}, []string{
		filepath.Join(a.o.Home, ".local", "bin", "omp"),
		filepath.Join(a.o.Home, ".bun", "bin", "omp"),
	})
}

// parseVersion turns `omp --version` output ("omp/19.7.0", or "omp v19.7.0")
// into the bare version.
func parseVersion(out string) string {
	f := strings.Fields(out)
	if len(f) == 0 {
		return ""
	}
	v := f[len(f)-1]
	if i := strings.LastIndex(v, "/"); i >= 0 {
		v = v[i+1:]
	}
	return strings.TrimPrefix(v, "v")
}

func (a *Adapter) pluginsDir() string { return filepath.Join(a.configDir, "plugins") }
func (a *Adapter) skillsDir() string  { return filepath.Join(a.configDir, "agent", "skills") }
func (a *Adapter) mcpPath() string    { return filepath.Join(a.configDir, "agent", "mcp.json") }

// listed is the capability of reading a resource from OMP's files.
var listed = domain.Capability{Supported: true, Via: domain.ViaFile}

// capabilities is OMP's action table. Each CLI Command shows the argv
// mutator.go runs. Under a config directory override the CLI actions are
// unsupported (see Adapter.cliBlocked).
func (a *Adapter) capabilities() domain.Capabilities {
	cli := shared.CLI
	if a.cliBlocked {
		cli = func(string) domain.Capability { return domain.Capability{} }
	}
	return domain.Capabilities{
		domain.KindMarketplace: {
			domain.ActList:   listed,
			domain.ActAdd:    cli("omp plugin marketplace add <source>"),
			domain.ActRemove: cli("omp plugin marketplace remove <name>"),
			domain.ActUpdate: cli("omp plugin marketplace update <name>"),
			domain.ActEdit:   cli("omp plugin marketplace remove <name> && omp plugin marketplace add <source>"),
		},
		domain.KindPlugin: {
			domain.ActList:    listed,
			domain.ActAdd:     cli("omp plugin install <id>"),
			domain.ActRemove:  cli("omp plugin uninstall <id>"),
			domain.ActEnable:  cli("omp plugin enable <id>"),
			domain.ActDisable: cli("omp plugin disable <id>"),
			domain.ActUpdate:  cli("omp plugin marketplace update <marketplace> (marketplace plugins only) && omp plugin upgrade <id>"),
		},
		domain.KindSkill: shared.SkillCaps(a.skillsDir()),
		domain.KindMCP: {
			domain.ActList:   listed,
			domain.ActView:   listed,
			domain.ActAdd:    shared.File(a.mcpPath()),
			domain.ActEdit:   shared.File(a.mcpPath()),
			domain.ActRemove: shared.File(a.mcpPath()),
			// OMP has no enabled flag for MCP servers, and disabling is
			// never emulated by removing the entry.
			domain.ActEnable:  {},
			domain.ActDisable: {},
		},
	}
}
