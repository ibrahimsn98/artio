// Package opencode is the OpenCode tool adapter. OpenCode has no
// marketplaces and no CLI commands that change its config, so the adapter
// reads and edits files only: the global opencode.json[c] (plugins and MCP
// servers, in either of OpenCode's two config shapes; see shape.go), the
// local plugins in plugins/ and plugin/, and the skills in skills/ and
// skill/. The opencode binary is run only for `--version`.
package opencode

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// xdgConfigHome relocates the user's config directories.
const xdgConfigHome = "XDG_CONFIG_HOME"

// Config file names in the config directory. OpenCode reads both; which one
// wins when both exist is not documented, so artio uses opencode.jsonc,
// the file that can hold comments. A new file is opencode.json.
const (
	jsoncName = "opencode.jsonc"
	jsonName  = "opencode.json"
)

// Adapter exposes OpenCode. It is safe for concurrent use.
type Adapter struct {
	o shared.Options
	// configDir is OpenCode's global config directory (~/.config/opencode).
	configDir string
}

// New builds the adapter. The config directory is o.ConfigDir, else
// $XDG_CONFIG_HOME/opencode (when absolute), else <Home>/.config/opencode.
// OPENCODE_CONFIG_DIR is not consulted: it adds a config layer on top of
// the global directory instead of moving it.
func New(o shared.Options) *Adapter {
	a := &Adapter{o: o, configDir: o.ConfigDir}
	if a.configDir == "" && o.Getenv != nil {
		if xdg := o.Getenv(xdgConfigHome); filepath.IsAbs(xdg) {
			a.configDir = filepath.Join(xdg, "opencode")
		}
	}
	if a.configDir == "" {
		a.configDir = filepath.Join(o.Home, ".config", "opencode")
	}
	return a
}

// ID returns domain.OpenCode.
func (a *Adapter) ID() domain.ToolID { return domain.OpenCode }

// Info reports whether OpenCode is installed (an opencode binary or a config
// directory) and what artio can do with it.
func (a *Adapter) Info(ctx context.Context) (domain.Tool, error) {
	bin := a.binary()
	st, err := os.Stat(a.configDir)
	return domain.Tool{
		ID:           domain.OpenCode,
		Name:         domain.OpenCode.DisplayName(),
		ConfigDir:    a.configDir,
		Binary:       bin,
		Version:      shared.ToolVersion(ctx, a.o, bin, parseVersion),
		Detected:     bin != "" || (err == nil && st.IsDir()),
		Capabilities: a.capabilities(),
	}, nil
}

// Marketplaces returns nil: OpenCode has no marketplaces.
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

// binary resolves the opencode executable: the override, PATH, then the
// install script's and the usual local installers' locations.
func (a *Adapter) binary() string {
	return shared.ResolveBinary(a.o, []string{"opencode"}, []string{
		filepath.Join(a.o.Home, ".opencode", "bin", "opencode"),
		filepath.Join(a.o.Home, ".local", "bin", "opencode"),
	})
}

// semverToken matches the first semver-like token of `opencode --version`
// output, whose format is not documented.
var semverToken = regexp.MustCompile(`\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?`)

// parseVersion returns the first semver-like token of `opencode --version`
// output ("1.19.0", "opencode 2.0.3" or "v2.0.3"), or "" when it has none.
func parseVersion(out string) string {
	return semverToken.FindString(out)
}

// configPath is the config file artio reads and edits: opencode.jsonc when
// it exists, else opencode.json (created by the first edit when missing).
func (a *Adapter) configPath() string {
	jsonc := filepath.Join(a.configDir, jsoncName)
	if _, err := os.Stat(jsonc); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return jsonc
	}
	return filepath.Join(a.configDir, jsonName)
}

func (a *Adapter) skillsDir() string { return filepath.Join(a.configDir, "skills") }

// listed is the capability of reading a resource from OpenCode's files.
var listed = domain.Capability{Supported: true, Via: domain.ViaFile}

// capabilities is OpenCode's action table. Every change is a file edit:
// plugins and MCP servers in the config file, skills in their directory
// (or the shared skills installer for update). OpenCode has no plugin
// enabled flag.
func (a *Adapter) capabilities() domain.Capabilities {
	cfg := shared.File(a.configPath())
	return domain.Capabilities{
		domain.KindPlugin: {
			domain.ActList:    listed,
			domain.ActAdd:     cfg,
			domain.ActRemove:  cfg,
			domain.ActUpdate:  cfg,
			domain.ActEnable:  {},
			domain.ActDisable: {},
		},
		domain.KindSkill: shared.SkillCaps(a.skillsDir()),
		domain.KindMCP: {
			domain.ActList:    listed,
			domain.ActView:    listed,
			domain.ActAdd:     cfg,
			domain.ActEdit:    cfg,
			domain.ActRemove:  cfg,
			domain.ActEnable:  cfg,
			domain.ActDisable: cfg,
		},
	}
}
