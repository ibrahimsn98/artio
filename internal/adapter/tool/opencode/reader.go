package opencode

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

// config is the config file as read from disk.
type config struct {
	path  string
	doc   *jsonedit.Doc // nil when there is no config file
	shape shape
}

// loadConfig reads and parses the config file and detects its shape. A
// missing file gives a config with a nil doc; a file that does not parse
// (or whose root is not an object) gives a *fsx.ParseError naming it.
func (a *Adapter) loadConfig() (config, error) {
	p := a.configPath()
	b, err := os.ReadFile(p) //nolint:gosec // G304: OpenCode's own config file
	if errors.Is(err, fs.ErrNotExist) {
		return config{path: p}, nil
	}
	if err != nil {
		return config{}, fmt.Errorf("read %s: %w", p, err)
	}
	d, err := jsonedit.Parse(b)
	if err != nil {
		return config{}, &fsx.ParseError{Path: p, Err: err}
	}
	// A file with no shape marker has nothing to list: V1 reads it as well
	// as V2 would, without asking opencode for its version.
	sh, _, err := detectShape(d)
	if err != nil {
		return config{}, &fsx.ParseError{Path: p, Err: err}
	}
	return config{path: p, doc: d, shape: sh}, nil
}

// pluginArray returns the elements of the shape's plugin array in d, raw
// and in order; a missing key gives none. Any other value than an array (or
// null) gives a *fsx.ParseError naming path.
func pluginArray(d *jsonedit.Doc, sh shape, path string) ([]json.RawMessage, error) {
	var arr []json.RawMessage
	if _, err := d.Get(jsonedit.Pointer(sh.pluginKey()), &arr); err != nil {
		return nil, &fsx.ParseError{Path: path, Err: err}
	}
	return arr, nil
}

// configPlugins returns the plugins the config file's plugin array names,
// in order. Filter entries and unknown forms are skipped.
func (a *Adapter) configPlugins() ([]domain.Plugin, error) {
	c, err := a.loadConfig()
	if err != nil || c.doc == nil {
		return nil, err
	}
	arr, err := pluginArray(c.doc, c.shape, c.path)
	if err != nil {
		return nil, err
	}
	var out []domain.Plugin
	for _, raw := range arr {
		if e := parseEntry(raw); e.id != "" {
			out = append(out, e.plugin())
		}
	}
	return out, nil
}

// pluginDirs are the directories OpenCode loads local plugins from;
// plugins/ is the documented one, plugin/ the older name.
func (a *Adapter) pluginDirs() []string {
	return []string{filepath.Join(a.configDir, "plugins"), filepath.Join(a.configDir, "plugin")}
}

// localPlugins returns the local plugins in pluginDirs: .js and .ts files
// and plugin package directories (holding a package.json, index.ts or
// index.js), each read-only, with its file name as ID and its path as
// Source. Hidden entries and node_modules are skipped; missing directories
// give none.
func (a *Adapter) localPlugins() ([]domain.Plugin, error) {
	var out []domain.Plugin
	for _, dir := range a.pluginDirs() {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list plugins in %s: %w", dir, err)
		}
		for _, e := range entries {
			name := e.Name()
			p := filepath.Join(dir, name)
			if strings.HasPrefix(name, ".") || name == "node_modules" || !isLocalPlugin(p) {
				continue
			}
			out = append(out, domain.Plugin{ID: name, Name: name, Source: p, Scope: domain.ScopeUser, ReadOnly: true})
		}
	}
	return out, nil
}

// isLocalPlugin reports whether p (followed if a symlink) is a .js or .ts
// file, or a directory holding a package.json, index.ts or index.js.
func isLocalPlugin(p string) bool {
	st, err := os.Stat(p)
	switch {
	case err != nil:
		return false
	case st.Mode().IsRegular():
		ext := filepath.Ext(p)
		return ext == ".js" || ext == ".ts"
	case !st.IsDir():
		return false
	}
	for _, f := range []string{"package.json", "index.ts", "index.js"} {
		if fst, err := os.Stat(filepath.Join(p, f)); err == nil && fst.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// listPlugins returns the config file's plugins, then the local plugin
// files, each ID once (the first wins), sorted by ID. OpenCode has no
// plugin enabled state, so Enabled is nil.
func (a *Adapter) listPlugins() ([]domain.Plugin, error) {
	fromConfig, err := a.configPlugins()
	if err != nil {
		return nil, err
	}
	local, err := a.localPlugins()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Plugin, 0, len(fromConfig)+len(local))
	seen := map[string]bool{}
	for _, p := range slices.Concat(fromConfig, local) {
		if !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y domain.Plugin) int { return strings.Compare(x.ID, y.ID) })
	return out, nil
}

// skillDirs are the directories OpenCode loads global skills from; skills/
// is the documented one, skill/ the older name. OpenCode also reads
// ~/.claude/skills and ~/.agents/skills, but those are the Claude Code and
// shared-installer views, not OpenCode's.
func (a *Adapter) skillDirs() []string {
	return []string{a.skillsDir(), filepath.Join(a.configDir, "skill")}
}

// listSkills returns the skills in skillDirs, each name once (skills/ wins),
// sorted by name. One linked from ~/.agents/skills is a shared-installer
// skill.
func (a *Adapter) listSkills() ([]domain.Skill, error) {
	var all []domain.Skill
	seen := map[string]bool{}
	for _, dir := range a.skillDirs() {
		found, err := shared.ScanSkills(dir, shared.ScanOptions{SkipDot: true})
		if err != nil {
			return nil, err
		}
		for _, s := range found {
			if !seen[s.Name] {
				seen[s.Name] = true
				all = append(all, s)
			}
		}
	}
	slices.SortStableFunc(all, func(x, y domain.Skill) int { return strings.Compare(x.Name, y.Name) })
	lock, err := shared.LoadSkillLock(a.o.Home)
	if err != nil {
		return nil, err
	}
	return shared.AnnotateShared(all, lock, shared.AgentsSkillsDir(a.o.Home)), nil
}

// findSkill returns the listed skill called name.
func (a *Adapter) findSkill(name string) (domain.Skill, error) {
	skills, err := a.listSkills()
	if err != nil {
		return domain.Skill{}, err
	}
	i := slices.IndexFunc(skills, func(s domain.Skill) bool { return s.Name == name })
	if i < 0 {
		return domain.Skill{}, fmt.Errorf("%w: skill %q", domain.ErrNotFound, name)
	}
	return skills[i], nil
}

// servers decodes the shape's servers object of d, keyed by name; a missing
// key gives none. A value of the wrong type gives a *fsx.ParseError naming
// path.
func servers(d *jsonedit.Doc, sh shape, path string) (map[string]map[string]any, error) {
	var out map[string]map[string]any
	if _, err := d.Get(jsonedit.Pointer(sh.serverTokens()...), &out); err != nil {
		return nil, &fsx.ParseError{Path: path, Err: err}
	}
	return out, nil
}

// listMCP returns the config file's servers, sorted by name.
func (a *Adapter) listMCP() ([]domain.MCPServer, error) {
	c, err := a.loadConfig()
	if err != nil || c.doc == nil {
		return nil, err
	}
	raw, err := servers(c.doc, c.shape, c.path)
	if err != nil {
		return nil, err
	}
	out := make([]domain.MCPServer, 0, len(raw))
	for name, srv := range raw {
		out = append(out, mcpFromOpenCode(name, srv, c.shape))
	}
	slices.SortFunc(out, func(x, y domain.MCPServer) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

func (a *Adapter) getMCP(name string) (domain.MCPServer, error) {
	list, err := a.listMCP()
	if err != nil {
		return domain.MCPServer{}, err
	}
	i := slices.IndexFunc(list, func(s domain.MCPServer) bool { return s.Name == name })
	if i < 0 {
		return domain.MCPServer{}, a.mcpNotFound(name)
	}
	return list[i], nil
}

func (a *Adapter) mcpNotFound(name string) error {
	return fmt.Errorf("%w: mcp server %q in %s", domain.ErrNotFound, name, a.configPath())
}

// List implements port.PluginPort.
func (p pluginPort) List(context.Context) ([]domain.Plugin, error) {
	return p.listPlugins()
}

// Catalog is empty: OpenCode has no marketplaces.
func (pluginPort) Catalog(context.Context) ([]domain.CatalogEntry, error) {
	return nil, nil
}

// List implements port.SkillPort.
func (p skillPort) List(context.Context) ([]domain.Skill, error) {
	return p.listSkills()
}

// Get returns a skill with its parsed SKILL.md.
func (p skillPort) Get(_ context.Context, name string) (domain.SkillDetail, error) {
	s, err := p.findSkill(name)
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
