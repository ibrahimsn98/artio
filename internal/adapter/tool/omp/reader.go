package omp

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

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

// marketplaceDTO is one entry of marketplaces.json: sourceType is github,
// git, url or local, and sourceUri the repository, URL or path. The older
// guessed "source" object is still read when sourceType is absent.
type marketplaceDTO struct {
	Name        string          `json:"name"`
	SourceType  string          `json:"sourceType"`
	SourceURI   string          `json:"sourceUri"`
	Source      json.RawMessage `json:"source"`
	CatalogPath string          `json:"catalogPath"`
	UpdatedAt   string          `json:"updatedAt"`
}

// marketplacesFile is marketplaces.json (v1): an array of entries. A map of
// entries keyed by name is tolerated.
type marketplacesFile struct {
	Marketplaces json.RawMessage `json:"marketplaces"`
}

// lockFile is plugins/omp-plugins.lock.json: per bare plugin name, its
// enabled flag. The key of a scoped npm package ("@scope/pkg") is assumed to
// be the full package name; that is unverified (no real lock had one).
type lockFile struct {
	Plugins map[string]struct {
		Enabled *bool `json:"enabled"`
	} `json:"plugins"`
}

// packageFile is plugins/package.json (the npm plugins) and the package.json
// of an installed npm plugin.
type packageFile struct {
	Dependencies map[string]string `json:"dependencies"`
	Version      string            `json:"version"`
}

// installedPlugin is a marketplace plugin with the directory it lives in.
type installedPlugin struct {
	domain.Plugin
	installPath string
}

// readJSON decodes the JSON file at path into v. A missing file leaves v
// untouched and is not an error; invalid JSON gives a *fsx.ParseError naming
// path.
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // G304: OMP's own files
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

// parseSource reads a marketplace source: a Claude-style object, or the
// plain spec string ("owner/repo", a URL or an absolute path).
func parseSource(raw json.RawMessage) domain.MarketplaceSource {
	var spec string
	if json.Unmarshal(raw, &spec) != nil {
		return shared.ClaudeSource(raw)
	}
	switch {
	case filepath.IsAbs(spec):
		return domain.MarketplaceSource{Type: domain.SourceLocal, Value: spec}
	case strings.HasPrefix(spec, "http://"), strings.HasPrefix(spec, "https://"), strings.HasPrefix(spec, "ssh://"), strings.Contains(spec, "@"):
		return domain.MarketplaceSource{Type: domain.SourceGit, Value: spec}
	case strings.Count(spec, "/") == 1:
		return domain.MarketplaceSource{Type: domain.SourceGitHub, Value: spec}
	}
	return domain.MarketplaceSource{}
}

// marketplaceEntries returns the entries of marketplaces.json, sorted by name.
func (a *Adapter) marketplaceEntries() ([]marketplaceDTO, error) {
	p := filepath.Join(a.configDir, "marketplaces.json")
	var f marketplacesFile
	if err := readJSON(p, &f); err != nil {
		return nil, err
	}
	if len(f.Marketplaces) == 0 {
		return nil, nil
	}
	var list []marketplaceDTO
	err := json.Unmarshal(f.Marketplaces, &list)
	if err != nil {
		var byName map[string]marketplaceDTO
		if json.Unmarshal(f.Marketplaces, &byName) != nil {
			return nil, &fsx.ParseError{Path: p, Err: err}
		}
		for name, e := range byName {
			e.Name = name
			list = append(list, e)
		}
	}
	slices.SortFunc(list, func(x, y marketplaceDTO) int { return strings.Compare(x.Name, y.Name) })
	return list, nil
}

// entrySource maps sourceType and sourceUri to a MarketplaceSource.
func entrySource(e marketplaceDTO) domain.MarketplaceSource {
	types := map[string]domain.SourceType{
		"github": domain.SourceGitHub, "git": domain.SourceGit, "url": domain.SourceURL, "local": domain.SourceLocal,
	}
	if t, ok := types[e.SourceType]; ok {
		return domain.MarketplaceSource{Type: t, Value: e.SourceURI}
	}
	return parseSource(e.Source)
}

// listMarketplaces returns the marketplaces in marketplaces.json, sorted by
// name. Location is the directory of the catalog file: OMP's clone.
func (a *Adapter) listMarketplaces() ([]domain.Marketplace, error) {
	entries, err := a.marketplaceEntries()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Marketplace, 0, len(entries))
	for _, e := range entries {
		m := domain.Marketplace{
			Name: e.Name, Source: entrySource(e), LastUpdated: shared.ParseTime(e.UpdatedAt), Scope: domain.ScopeUser,
		}
		if e.CatalogPath != "" {
			m.Location = filepath.Dir(e.CatalogPath)
		}
		out = append(out, m)
	}
	return out, nil
}

// catalogPaths maps marketplace name to its catalogPath.
func (a *Adapter) catalogPaths() (map[string]string, error) {
	entries, err := a.marketplaceEntries()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		out[e.Name] = e.CatalogPath
	}
	return out, nil
}

// installedPlugins returns the marketplace plugins in installed_plugins.json,
// sorted by ID, without their enabled state.
func (a *Adapter) installedPlugins() ([]installedPlugin, error) {
	p := filepath.Join(a.pluginsDir(), "installed_plugins.json")
	b, err := os.ReadFile(p) //nolint:gosec // G304: OMP's own file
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
		i := slices.IndexFunc(entries, func(e shared.InstalledEntry) bool {
			return e.Scope == string(domain.ScopeUser) || e.Scope == ""
		})
		if i < 0 {
			continue
		}
		e := entries[i]
		name, mkt := shared.SplitPluginID(id)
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

// npmPlugins returns the plugins in plugins/package.json#dependencies: the ID
// is the package name (never split like name@marketplace; "@scope/pkg" is
// one name), Source its version spec, and Version the installed version when
// node_modules has it.
func (a *Adapter) npmPlugins() ([]domain.Plugin, error) {
	var pkg packageFile
	if err := readJSON(filepath.Join(a.pluginsDir(), "package.json"), &pkg); err != nil {
		return nil, err
	}
	out := make([]domain.Plugin, 0, len(pkg.Dependencies))
	for name, spec := range pkg.Dependencies {
		p := domain.Plugin{ID: name, Name: name, Source: spec, Scope: domain.ScopeUser}
		var inst packageFile
		if readJSON(filepath.Join(a.pluginsDir(), "node_modules", filepath.FromSlash(name), "package.json"), &inst) == nil {
			p.Version = inst.Version
		}
		out = append(out, p)
	}
	return out, nil
}

// listPlugins returns the marketplace and npm plugins, sorted by ID. Enabled
// comes from omp-plugins.lock.json#plugins[<bare name>].enabled and is nil
// for a plugin the lock does not mention.
func (a *Adapter) listPlugins() ([]domain.Plugin, error) {
	installed, err := a.installedPlugins()
	if err != nil {
		return nil, err
	}
	npm, err := a.npmPlugins()
	if err != nil {
		return nil, err
	}
	var lock lockFile
	if err := readJSON(filepath.Join(a.pluginsDir(), "omp-plugins.lock.json"), &lock); err != nil {
		return nil, err
	}
	out := make([]domain.Plugin, 0, len(installed)+len(npm))
	for _, p := range installed {
		out = append(out, p.Plugin)
	}
	out = append(out, npm...)
	for i, p := range out {
		if e, ok := lock.Plugins[p.Name]; ok && e.Enabled != nil {
			on := *e.Enabled
			out[i].Enabled = &on
		}
	}
	slices.SortFunc(out, func(x, y domain.Plugin) int { return strings.Compare(x.ID, y.ID) })
	return out, nil
}

// readManifest parses the catalog file of a marketplace. ok is false when
// there is none (not cloned yet).
func readManifest(p string) (m shared.MarketplaceManifest, ok bool, err error) {
	b, err := os.ReadFile(p) //nolint:gosec // G304: a catalog OMP manages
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

// listSkills returns the skills in agent/skills, then each marketplace
// plugin's skills (read-only). Plugin skills are best effort: when
// installed_plugins.json cannot be read they are left out.
func (a *Adapter) listSkills() ([]domain.Skill, error) {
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
	return skills, nil
}

// mcpPointer addresses one server of agent/mcp.json.
func mcpPointer(name string) string { return jsonedit.Pointer("mcpServers", name) }

// listMCP returns the servers in agent/mcp.json#mcpServers, sorted by name.
// The file may hold comments; a missing file or key gives no servers.
//
// Secret Extra keys (audit): the file is Claude-shaped, so an "env" or
// "headers" of a shape that lands in Extra is declared (see
// shared.MCPFromClaudeJSON). OMP derives from Pi, whose servers carry an
// "auth" token and an "oauth" client secret; OMP declares both too, which
// costs nothing when they are absent. alwaysLoad, timeout and cwd are not
// secret.
func (a *Adapter) listMCP() ([]domain.MCPServer, error) {
	p := a.mcpPath()
	b, err := os.ReadFile(p) //nolint:gosec // G304: OMP's own file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", p, err)
	}
	doc, err := jsonedit.Parse(b)
	if err != nil {
		return nil, &fsx.ParseError{Path: p, Err: err}
	}
	var servers map[string]map[string]any
	if _, err := doc.Get(jsonedit.Pointer("mcpServers"), &servers); err != nil {
		return nil, &fsx.ParseError{Path: p, Err: err}
	}
	out := make([]domain.MCPServer, 0, len(servers))
	for name, raw := range servers {
		s := shared.MCPFromClaudeJSON(name, raw)
		shared.DeclareSecretExtra(&s, "auth", "oauth")
		out = append(out, s)
	}
	slices.SortFunc(out, func(x, y domain.MCPServer) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

func (a *Adapter) getMCP(name string) (domain.MCPServer, error) {
	servers, err := a.listMCP()
	if err != nil {
		return domain.MCPServer{}, err
	}
	i := slices.IndexFunc(servers, func(s domain.MCPServer) bool { return s.Name == name })
	if i < 0 {
		return domain.MCPServer{}, fmt.Errorf("%w: mcp server %q in %s", domain.ErrNotFound, name, a.mcpPath())
	}
	return servers[i], nil
}

// List implements port.MarketplacePort.
func (p marketplacePort) List(context.Context) ([]domain.Marketplace, error) {
	return p.listMarketplaces()
}

// List implements port.PluginPort.
func (p pluginPort) List(context.Context) ([]domain.Plugin, error) {
	return p.listPlugins()
}

// Catalog lists the plugins each marketplace's catalog offers, marking the
// installed ones. A marketplace without a catalog file is skipped.
func (p pluginPort) Catalog(context.Context) ([]domain.CatalogEntry, error) {
	mkts, err := p.listMarketplaces()
	if err != nil {
		return nil, err
	}
	paths, err := p.catalogPaths()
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
		if paths[m.Name] == "" {
			continue
		}
		manifest, ok, err := readManifest(paths[m.Name])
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

// Get returns one server, unmasked.
func (p mcpPort) Get(_ context.Context, name string) (domain.MCPServer, error) {
	return p.getMCP(name)
}
