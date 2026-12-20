package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

// settingsDTO holds the keys artio reads from <ConfigDir>/settings.json.
type settingsDTO struct {
	// EnabledPlugins maps a plugin ID to true or false.
	EnabledPlugins map[string]any `json:"enabledPlugins"`
	// ExtraKnownMarketplaces declares marketplaces that may not be added yet.
	ExtraKnownMarketplaces map[string]marketplaceDTO `json:"extraKnownMarketplaces"`
	// SkillOverrides maps a skill name to a mode; "off" disables it.
	SkillOverrides map[string]any `json:"skillOverrides"`
}

// marketplaceDTO is one entry of plugins/known_marketplaces.json (and of
// settings.json#extraKnownMarketplaces, which has only source).
type marketplaceDTO struct {
	Source          json.RawMessage `json:"source"`
	InstallLocation string          `json:"installLocation"`
	LastUpdated     string          `json:"lastUpdated"`
	AutoUpdate      bool            `json:"autoUpdate"`
}

// claudeJSONDTO holds the key artio reads from .claude.json. The
// project-scoped servers under "projects" are out of scope.
type claudeJSONDTO struct {
	MCPServers map[string]map[string]any `json:"mcpServers"`
}

// skillUsageDTO is one entry of .claude.json#skillUsage, Claude Code's own
// record of the skills that the user or the model started.
type skillUsageDTO struct {
	UsageCount int `json:"usageCount"`
	// LastUsedAt is in Unix milliseconds.
	LastUsedAt int64 `json:"lastUsedAt"`
}

// installedPlugin is a user-scope install with the directory it lives in.
type installedPlugin struct {
	domain.Plugin
	installPath string
}

func (a *Adapter) pluginsDir() string { return filepath.Join(a.configDir, "plugins") }

// readJSON decodes the JSON file at path into v. A missing file leaves v
// untouched and is not an error; invalid JSON gives a *fsx.ParseError naming
// path.
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // G304: Claude Code's own files
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return &fsx.ParseError{Path: path, Err: err}
	}
	return nil
}

func (a *Adapter) readSettings() (settingsDTO, error) {
	var s settingsDTO
	err := readJSON(filepath.Join(a.configDir, "settings.json"), &s)
	return s, err
}

// listMarketplaces returns the marketplaces in known_marketplaces.json plus
// those only declared in settings.json (with no Location), sorted by name.
func (a *Adapter) listMarketplaces() ([]domain.Marketplace, error) {
	var known map[string]marketplaceDTO
	if err := readJSON(filepath.Join(a.pluginsDir(), "known_marketplaces.json"), &known); err != nil {
		return nil, err
	}
	set, err := a.readSettings()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Marketplace, 0, len(known)+len(set.ExtraKnownMarketplaces))
	for name, m := range known {
		out = append(out, toMarketplace(name, m))
	}
	for name, m := range set.ExtraKnownMarketplaces {
		if _, ok := known[name]; !ok {
			m.InstallLocation, m.LastUpdated = "", ""
			out = append(out, toMarketplace(name, m))
		}
	}
	slices.SortFunc(out, func(x, y domain.Marketplace) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

func toMarketplace(name string, m marketplaceDTO) domain.Marketplace {
	return domain.Marketplace{
		Name:        name,
		Source:      shared.ClaudeSource(m.Source),
		Location:    m.InstallLocation,
		LastUpdated: shared.ParseTime(m.LastUpdated),
		AutoUpdate:  m.AutoUpdate,
		Scope:       domain.ScopeUser,
	}
}

// installedPlugins returns the user-scope installs in installed_plugins.json,
// sorted by ID, without their enabled state.
func (a *Adapter) installedPlugins() ([]installedPlugin, error) {
	p := filepath.Join(a.pluginsDir(), "installed_plugins.json")
	b, err := os.ReadFile(p) //nolint:gosec // G304: Claude Code's own file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", p, err)
	}
	byID, err := shared.ParseInstalledPlugins(b, p)
	if err != nil {
		return nil, err
	}
	out := make([]installedPlugin, 0, len(byID))
	for id, entries := range byID {
		i := slices.IndexFunc(entries, func(e shared.InstalledEntry) bool { return e.Scope == string(domain.ScopeUser) })
		if i < 0 {
			continue
		}
		e := entries[i]
		name, mkt := domain.SplitPluginID(id)
		out = append(out, installedPlugin{
			Plugin: domain.Plugin{
				ID: id, Name: name, Marketplace: mkt, Version: e.Version, CommitSHA: e.GitCommitSha,
				InstalledAt: e.InstalledAt, UpdatedAt: e.LastUpdated, Scope: domain.ScopeUser,
			},
			installPath: e.InstallPath,
		})
	}
	slices.SortFunc(out, func(x, y installedPlugin) int { return strings.Compare(x.ID, y.ID) })
	return out, nil
}

// installPaths maps each user-scope plugin's ID to the directory of its
// installed copy.
func (a *Adapter) installPaths() (map[string]string, error) {
	installed, err := a.installedPlugins()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(installed))
	for _, p := range installed {
		out[p.ID] = p.installPath
	}
	return out, nil
}

// listPlugins returns the user-scope plugins. Enabled comes from
// settings.json#enabledPlugins and is nil for a plugin it does not mention.
func (a *Adapter) listPlugins() ([]domain.Plugin, error) {
	installed, err := a.installedPlugins()
	if err != nil {
		return nil, err
	}
	set, err := a.readSettings()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Plugin, len(installed))
	for i, p := range installed {
		out[i] = p.Plugin
		if on, ok := set.EnabledPlugins[p.ID].(bool); ok {
			out[i].Enabled = &on
		}
	}
	return out, nil
}

// manifestPath returns the catalog file of a marketplace's local copy:
// <loc>/.claude-plugin/marketplace.json, or loc itself when it is a file.
func manifestPath(loc string) string {
	if st, err := os.Stat(loc); err == nil && !st.IsDir() {
		return loc
	}
	return filepath.Join(loc, ".claude-plugin", "marketplace.json")
}

// readManifest parses the catalog of the marketplace copy at loc. ok is
// false when there is none (not cloned yet).
func readManifest(loc string) (m shared.MarketplaceManifest, ok bool, err error) {
	p := manifestPath(loc)
	b, err := os.ReadFile(p) //nolint:gosec // G304: a marketplace clone Claude Code manages
	if errors.Is(err, fs.ErrNotExist) {
		return m, false, nil
	}
	if err != nil {
		return m, false, fmt.Errorf("read %s: %w", p, err)
	}
	m, err = shared.ParseMarketplaceManifest(b)
	if err != nil {
		return m, false, &fsx.ParseError{Path: p, Err: err}
	}
	return m, true, nil
}

// skillUsage returns Claude Code's record of used skills by the name it gives
// them (see usageName). It is best effort: the record is undocumented, so one
// that is missing or looks different counts as no record.
func (a *Adapter) skillUsage() map[string]domain.Usage {
	var f struct {
		SkillUsage map[string]skillUsageDTO `json:"skillUsage"`
	}
	if err := readJSON(a.claudeJSON, &f); err != nil {
		return nil
	}
	out := make(map[string]domain.Usage, len(f.SkillUsage))
	for name, u := range f.SkillUsage {
		if u.UsageCount > 0 && u.LastUsedAt > 0 {
			out[name] = domain.Usage{Count: u.UsageCount, LastUsed: time.UnixMilli(u.LastUsedAt).UTC()}
		}
	}
	return out
}

// usageName is the name Claude Code records a skill's use under: a plugin's
// skill as "plugin:skill", any other by its own name.
func usageName(s domain.Skill) string {
	if s.PluginID == "" {
		return s.Name
	}
	plugin, _ := domain.SplitPluginID(s.PluginID)
	return plugin + ":" + s.Name
}

// listSkills returns the user and shared-installer skills in
// <ConfigDir>/skills, then each user-scope plugin's skills (read-only).
// Plugin skills are best effort: when installed_plugins.json cannot be read
// they are left out and the other skills are still listed. A skill is
// disabled when settings.json#skillOverrides sets it "off". Usage comes from
// .claude.json#skillUsage.
func (a *Adapter) listSkills() ([]domain.Skill, error) {
	set, err := a.readSettings()
	if err != nil {
		return nil, err
	}
	user, err := shared.ScanSkills(a.skillsDir(), shared.ScanOptions{SkipDot: true})
	if err != nil {
		return nil, err
	}
	lock, err := shared.LoadSkillLock(a.o.Home)
	if err != nil {
		return nil, err
	}
	skills := shared.AnnotateShared(user, lock, shared.AgentsSkillsDir(a.o.Home))
	if plugins, err := a.installedPlugins(); err == nil {
		for _, p := range plugins {
			if p.installPath == "" {
				continue
			}
			found, err := shared.ScanSkills(filepath.Join(p.installPath, "skills"), shared.ScanOptions{
				Origin: domain.OriginPlugin, PluginID: p.ID, ReadOnly: true, SkipDot: true,
			})
			if err == nil {
				skills = append(skills, found...)
			}
		}
	}
	usage := a.skillUsage()
	for i := range skills {
		mode, _ := set.SkillOverrides[skills[i].Name].(string)
		on := mode != "off"
		skills[i].Enabled = &on
		if u, ok := usage[usageName(skills[i])]; ok {
			skills[i].Usage = &u
		}
	}
	return skills, nil
}

// listMCP returns the user-scope servers in .claude.json, sorted by name.
//
// Secret Extra keys (audit): only an "env" or "headers" of a shape that
// lands in Extra, which shared.MCPFromClaudeJSON declares. "oauth" holds a
// client id and callback port (Claude keeps the client secret in the
// keychain); alwaysLoad, timeout and headersHelper (a command) are not
// secret.
func (a *Adapter) listMCP() ([]domain.MCPServer, error) {
	var f claudeJSONDTO
	if err := readJSON(a.claudeJSON, &f); err != nil {
		return nil, err
	}
	out := make([]domain.MCPServer, 0, len(f.MCPServers))
	for name, raw := range f.MCPServers {
		out = append(out, shared.MCPFromClaudeJSON(name, raw))
	}
	slices.SortFunc(out, func(x, y domain.MCPServer) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

// List implements port.MarketplacePort.
func (p marketplacePort) List(context.Context) ([]domain.Marketplace, error) {
	return p.listMarketplaces()
}

// List implements port.PluginPort.
func (p pluginPort) List(context.Context) ([]domain.Plugin, error) {
	return p.listPlugins()
}

// Catalog lists the plugins each marketplace's local copy offers, marking
// the installed ones. A marketplace without a local copy is skipped.
func (p pluginPort) Catalog(context.Context) ([]domain.CatalogEntry, error) {
	mkts, err := p.listMarketplaces()
	if err != nil {
		return nil, err
	}
	installed, err := p.installedPlugins()
	if err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(installed))
	for _, ip := range installed {
		have[ip.ID] = true
	}
	var out []domain.CatalogEntry
	for _, m := range mkts {
		if m.Location == "" {
			continue
		}
		manifest, ok, err := readManifest(m.Location)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for _, e := range manifest.Plugins {
			out = append(out, domain.CatalogEntry{
				Name: e.Name, Marketplace: m.Name, Description: e.Description, Version: e.Version,
				Category: e.Category, Installed: have[e.Name+"@"+m.Name],
			})
		}
	}
	return out, nil
}

// List implements port.SkillPort.
func (p skillPort) List(context.Context) ([]domain.Skill, error) {
	return p.listSkills()
}

// Get returns a skill with its parsed SKILL.md.
func (p skillPort) Get(_ context.Context, name string) (domain.SkillDetail, error) {
	s, err := shared.FindSkill(p.listSkills, name)
	if err != nil {
		return domain.SkillDetail{}, err
	}
	return shared.SkillDetailOf(s)
}

// List implements port.MCPPort.
func (p mcpPort) List(context.Context) ([]domain.MCPServer, error) {
	return p.listMCP()
}

// Get returns one user-scope server, unmasked.
func (p mcpPort) Get(_ context.Context, name string) (domain.MCPServer, error) {
	return p.getMCP(name)
}

func (a *Adapter) getMCP(name string) (domain.MCPServer, error) {
	servers, err := a.listMCP()
	if err != nil {
		return domain.MCPServer{}, err
	}
	i := slices.IndexFunc(servers, func(s domain.MCPServer) bool { return s.Name == name })
	if i < 0 {
		return domain.MCPServer{}, fmt.Errorf("%w: mcp server %q in %s", domain.ErrNotFound, name, a.claudeJSON)
	}
	return servers[i], nil
}
