package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

// systemDir holds Codex's built-in skills, which are read-only.
const systemDir = ".system"

// localCatalogPath is where a local Codex marketplace keeps its catalog.
const localCatalogPath = ".agents/plugins/marketplace.json"

// pluginManifestPath is where a Codex plugin keeps its manifest, under its
// directory.
const pluginManifestPath = ".codex-plugin/plugin.json"

// remoteRecord is the file Codex writes beside the version directories of a
// plugin it installed from the user's ChatGPT account.
const remoteRecord = ".codex-remote-plugin-install.json"

// Each resource decodes only its own section of config.toml, so a value of
// the wrong type in one section fails that resource alone.

// marketplacesSection is config.toml's [marketplaces.<name>] tables.
type marketplacesSection struct {
	Marketplaces map[string]struct {
		SourceType string `toml:"source_type"`
		Source     string `toml:"source"`
		Ref        string `toml:"ref"`
	} `toml:"marketplaces"`
}

// pluginsSection is config.toml's [plugins."<name>@<marketplace>"] tables.
type pluginsSection struct {
	Plugins map[string]struct {
		Enabled *bool `toml:"enabled"`
	} `toml:"plugins"`
}

// mcpSection is config.toml's [mcp_servers.<name>] tables.
type mcpSection struct {
	MCPServers map[string]map[string]any `toml:"mcp_servers"`
}

// installedPlugin is a plugin with its cached version directory ("" when
// the cache has none).
type installedPlugin struct {
	domain.Plugin
	dir string
}

// readConfig decodes config.toml into v. A missing file leaves v untouched
// and is not an error; invalid TOML, or a value of the wrong type for v,
// gives a *fsx.ParseError naming the file.
func (a *Adapter) readConfig(v any) error {
	p := a.configPath()
	b, err := os.ReadFile(p) //nolint:gosec // G304: Codex's own config file
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", p, err)
	}
	if err := toml.Unmarshal(b, v); err != nil {
		return &fsx.ParseError{Path: p, Err: err}
	}
	return nil
}

// marketplaceSource maps a [marketplaces.<name>] table to a source. Only
// source_type "local" has been seen in a real config. For any other value
// the type is inferred from the source string (an absolute path, a git URL
// or owner/repo); a source that matches none keeps its value with no type.
func marketplaceSource(typ, src, ref string) domain.MarketplaceSource {
	s := domain.MarketplaceSource{Value: src, Ref: ref}
	switch {
	case typ == "local" || filepath.IsAbs(src):
		s.Type = domain.SourceLocal
	case domain.MarketplaceSource{Type: domain.SourceGit, Value: src}.Validate() == nil:
		s.Type = domain.SourceGit
	case domain.MarketplaceSource{Type: domain.SourceGitHub, Value: src}.Validate() == nil:
		s.Type = domain.SourceGitHub
	}
	return s
}

// isGit reports whether a marketplace is a git repository, which Codex
// snapshots somewhere config.toml does not record.
func isGit(s domain.MarketplaceSource) bool {
	return s.Type == domain.SourceGit || s.Type == domain.SourceGitHub
}

// listMarketplaces returns the marketplaces in config.toml, sorted by name.
// A local marketplace's Location is its source directory; a git one's
// snapshot location is unknown.
func (a *Adapter) listMarketplaces() ([]domain.Marketplace, error) {
	var cfg marketplacesSection
	if err := a.readConfig(&cfg); err != nil {
		return nil, err
	}
	out := make([]domain.Marketplace, 0, len(cfg.Marketplaces))
	for name, e := range cfg.Marketplaces {
		m := domain.Marketplace{Name: name, Source: marketplaceSource(e.SourceType, e.Source, e.Ref), Scope: domain.ScopeUser}
		if m.Source.Type == domain.SourceLocal {
			m.Location = m.Source.Value
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(x, y domain.Marketplace) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

// installedPlugins returns the plugins in config.toml and those Codex
// installed from the user's ChatGPT account (remotePluginIDs), sorted by
// ID. Enabled is nil for a plugin without a table, or whose table has no
// enabled key.
func (a *Adapter) installedPlugins() ([]installedPlugin, error) {
	var cfg pluginsSection
	if err := a.readConfig(&cfg); err != nil {
		return nil, err
	}
	out := make([]installedPlugin, 0, len(cfg.Plugins))
	for id, e := range cfg.Plugins {
		out = append(out, a.cachedPlugin(id, e.Enabled))
	}
	for _, id := range a.remotePluginIDs() {
		if _, ok := cfg.Plugins[id]; !ok {
			out = append(out, a.cachedPlugin(id, nil))
		}
	}
	slices.SortFunc(out, func(x, y installedPlugin) int { return strings.Compare(x.ID, y.ID) })
	return out, nil
}

// cachedPlugin is plugin id with its cached version, marked Remote when
// Codex installed it from the user's ChatGPT account.
func (a *Adapter) cachedPlugin(id string, enabled *bool) installedPlugin {
	name, mkt := domain.SplitPluginID(id)
	version, dir := a.cachedVersion(mkt, name)
	return installedPlugin{
		Plugin: domain.Plugin{
			ID: id, Name: name, Marketplace: mkt, Version: version, Enabled: enabled, Scope: domain.ScopeUser,
			Remote: a.isRemote(mkt, name),
		},
		dir: dir,
	}
}

// remotePluginIDs returns the ID of each plugin directory in the cache,
// plugins/cache/<mkt>/<name>/, that holds remoteRecord: the plugins Codex
// installed from the user's ChatGPT account, which config.toml does not
// list. Hidden directories, and names with an "@", which would not split
// back out of the ID, are skipped. A cache that cannot be read gives none.
func (a *Adapter) remotePluginIDs() []string {
	var ids []string
	mkts, _ := os.ReadDir(a.cacheDir())
	for _, m := range mkts {
		plugins, _ := os.ReadDir(filepath.Join(a.cacheDir(), m.Name()))
		for _, p := range plugins {
			mkt, name := m.Name(), p.Name()
			if strings.HasPrefix(mkt, ".") || strings.HasPrefix(name, ".") || strings.Contains(mkt+name, "@") || !a.isRemote(mkt, name) {
				continue
			}
			ids = append(ids, name+"@"+mkt)
		}
	}
	return ids
}

// isRemote reports whether Codex installed plugin <name>@<mkt> from the
// user's ChatGPT account: its cache directory holds remoteRecord as a
// regular file.
func (a *Adapter) isRemote(mkt, name string) bool {
	if !pathElem(mkt) || !pathElem(name) {
		return false
	}
	st, err := os.Stat(filepath.Join(a.cacheDir(), mkt, name, remoteRecord))
	return err == nil && st.Mode().IsRegular()
}

// cachedVersion returns a plugin's version directory in
// plugins/cache/<mkt>/<name>/: the only subdirectory, or else the newest by
// mtime (a tie goes to the greater name). Files and hidden entries (staging)
// are not versions, and a name that is not a single path element is never
// looked up.
func (a *Adapter) cachedVersion(mkt, name string) (version, dir string) {
	if !pathElem(mkt) || !pathElem(name) {
		return "", ""
	}
	base := filepath.Join(a.cacheDir(), mkt, name)
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", ""
	}
	var newest time.Time
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, ".") {
			continue
		}
		st, err := os.Stat(filepath.Join(base, n))
		if err != nil || !st.IsDir() {
			continue
		}
		if t := st.ModTime(); version == "" || t.After(newest) || (t.Equal(newest) && n > version) {
			version, newest = n, t
		}
	}
	if version == "" {
		return "", ""
	}
	return version, filepath.Join(base, version)
}

// pathElem reports whether s is one path element that stays where it is
// joined.
func pathElem(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// listSkills returns the skills in <ConfigDir>/skills (the built-in ones in
// .system read-only), then each cached plugin's skills (read-only). Plugin
// skills are best effort: when config.toml cannot be read they are left
// out.
func (a *Adapter) listSkills() ([]domain.Skill, error) {
	user, err := shared.ScanSkills(a.skillsDir(), shared.ScanOptions{SkipDot: true, SystemDir: systemDir})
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
			if p.dir == "" {
				continue
			}
			found, err := shared.ScanSkills(filepath.Join(p.dir, "skills"), shared.ScanOptions{
				Origin: domain.OriginPlugin, PluginID: p.ID, ReadOnly: true, SkipDot: true,
			})
			if err == nil {
				skills = append(skills, found...)
			}
		}
	}
	return skills, nil
}

// mcpFromTOML converts one [mcp_servers.<name>] table. command and args make
// a stdio server, url an http one (Codex speaks streamable HTTP). The env
// and http_headers tables land in Env and Headers, every member stringified
// so that masking covers it; enabled is Enabled. Every other key, and a
// known key whose value has an unexpected type, is kept in Extra so that an
// edit writes it back.
//
// Secret Extra keys (audit): a literal "bearer_token" (older Codex
// versions), and an "env" or "http_headers" that is not a table, are
// declared in SecretExtra. bearer_token_env_var, env_vars and the values of
// env_http_headers name environment variables, not their values, and cwd,
// the timeouts and the tool lists are not secret.
func mcpFromTOML(name string, raw map[string]any) domain.MCPServer {
	s := domain.MCPServer{Name: name, Scope: domain.ScopeUser}
	extra := map[string]any{}
	for k, v := range raw {
		ok := true
		switch k {
		case "command":
			s.Command, ok = v.(string)
		case "url":
			s.URL, ok = v.(string)
		case "args":
			s.Args, ok = shared.StringList(v)
		case "env":
			s.Env, ok = stringMap(v)
		case "http_headers":
			s.Headers, ok = stringMap(v)
		case "enabled":
			var on bool
			if on, ok = v.(bool); ok {
				s.Enabled = &on
			}
		default:
			ok = false
		}
		if !ok {
			extra[k] = v
		}
	}
	switch {
	case s.Command != "":
		s.Transport = domain.TransportStdio
	case s.URL != "":
		s.Transport = domain.TransportHTTP
	}
	if len(extra) > 0 {
		s.Extra = extra
	}
	shared.DeclareSecretExtra(&s, "bearer_token", "env", "http_headers")
	return s
}

// stringMap converts an env or http_headers table; ok is false only when v
// is not a table. A member that is not a string is stringified rather than
// split off into Extra, where masking would not cover it.
func stringMap(v any) (map[string]string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(m))
	for k, e := range m {
		switch x := e.(type) {
		case string:
			out[k] = x
		case int64:
			out[k] = strconv.FormatInt(x, 10)
		default:
			out[k] = fmt.Sprint(x)
		}
	}
	return out, true
}

// listMCP returns the servers in config.toml, sorted by name.
func (a *Adapter) listMCP() ([]domain.MCPServer, error) {
	var cfg mcpSection
	if err := a.readConfig(&cfg); err != nil {
		return nil, err
	}
	out := make([]domain.MCPServer, 0, len(cfg.MCPServers))
	for name, raw := range cfg.MCPServers {
		out = append(out, mcpFromTOML(name, raw))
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
		return domain.MCPServer{}, a.mcpNotFound(name)
	}
	return servers[i], nil
}

func (a *Adapter) mcpNotFound(name string) error {
	return fmt.Errorf("%w: mcp server %q in %s", domain.ErrNotFound, name, a.configPath())
}

// localCatalog lists a local marketplace's <source>/.agents/plugins/
// marketplace.json. A marketplace without one gives no entries.
func localCatalog(m domain.Marketplace, have map[string]bool) ([]domain.CatalogEntry, error) {
	p := filepath.Join(m.Source.Value, filepath.FromSlash(localCatalogPath))
	b, err := os.ReadFile(p) //nolint:gosec // G304: the marketplace's configured directory
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", p, err)
	}
	manifest, err := shared.ParseMarketplaceManifest(b)
	if err != nil {
		return nil, &fsx.ParseError{Path: p, Err: err}
	}
	out := make([]domain.CatalogEntry, 0, len(manifest.Plugins))
	for _, e := range manifest.Plugins {
		out = append(out, domain.CatalogEntry{
			Name: e.Name, Marketplace: m.Name, Description: e.Description, Version: e.Version,
			Category: e.Category, Installed: have[e.Name+"@"+m.Name],
		})
	}
	return out, nil
}

// pluginListItem is one plugin in `codex plugin list --json` output. Keys
// artio does not use (enabled, source, marketplaceSource, installPolicy,
// authPolicy, ...) are ignored.
type pluginListItem struct {
	PluginID        string `json:"pluginId"`
	Name            string `json:"name"`
	MarketplaceName string `json:"marketplaceName"`
	Version         string `json:"version"`
	Installed       bool   `json:"installed"`
}

// pluginList is `codex plugin list --json` output.
type pluginList struct {
	Installed []pluginListItem `json:"installed"`
	Available []pluginListItem `json:"available"`
}

// catalogArgs is the read-only command that lists a git marketplace's
// plugins from Codex's snapshot of it.
func catalogArgs(name string) []string {
	return []string{"plugin", "list", "--available", "--json", "--marketplace=" + name}
}

// cliCatalog lists a git marketplace through the codex CLI: the one read
// that is not a file read, because config.toml does not record where Codex
// keeps the snapshot. Output that holds no plugin list is an error naming
// the command, never an empty catalog.
func (a *Adapter) cliCatalog(ctx context.Context, name string) ([]domain.CatalogEntry, error) {
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return nil, err
	}
	args := catalogArgs(name)
	out, err := a.query(ctx, args)
	if err != nil {
		return nil, err
	}
	list, err := parsePluginList(out)
	if err != nil {
		return nil, fmt.Errorf("codex %s: %w", strings.Join(args, " "), err)
	}
	return catalogEntries(list, name), nil
}

// query runs a read-only codex command like shared.RunCLI does (empty stdin,
// the CLI timeout, Options.Env) and returns its whole stdout: RunCLI keeps
// only the last 4 KiB of output, too little for a catalog.
func (a *Adapter) query(ctx context.Context, args []string) (string, error) {
	bin := a.binary()
	if bin == "" {
		return "", domain.ErrBinaryNotFound
	}
	run := a.o.Runner
	if run == nil {
		run = execx.OSRunner{}
	}
	timeout := a.o.Timeout
	if timeout <= 0 {
		timeout = domain.DefaultCommandTimeout
	}
	res, err := run.Run(ctx, execx.Cmd{Path: bin, Args: args, Env: a.o.Env, Timeout: timeout})
	var ee *execx.ExitError
	switch {
	case err == nil:
		return res.Stdout, nil
	case errors.As(err, &ee):
		return "", &domain.CommandError{Cmd: ee.Cmd, ExitCode: ee.ExitCode, Stderr: domain.TailOutput(ee.Stderr)}
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("%w: %w", domain.ErrBinaryNotFound, err)
	}
	return "", err
}

// parsePluginList finds the plugin list in `codex plugin list --json`
// output: the first JSON object that starts a line and has an "installed"
// or "available" member. Log lines before and after it are skipped.
func parsePluginList(out string) (pluginList, error) {
	for off := 0; off < len(out); {
		next := len(out)
		if i := strings.IndexByte(out[off:], '\n'); i >= 0 {
			next = off + i + 1
		}
		line := out[off:next]
		if trimmed := strings.TrimLeft(line, " \t\r"); strings.HasPrefix(trimmed, "{") {
			start := off + len(line) - len(trimmed)
			var members map[string]json.RawMessage
			if json.NewDecoder(strings.NewReader(out[start:])).Decode(&members) == nil {
				if l, ok, err := decodePluginList(members); ok {
					return l, err
				}
			}
		}
		off = next
	}
	return pluginList{}, errors.New("no plugin list JSON object in the output")
}

// decodePluginList decodes the members of a candidate object; ok is false
// when it has neither list.
func decodePluginList(members map[string]json.RawMessage) (l pluginList, ok bool, err error) {
	for key, dst := range map[string]*[]pluginListItem{"installed": &l.Installed, "available": &l.Available} {
		raw, has := members[key]
		if !has {
			continue
		}
		ok = true
		if err := json.Unmarshal(raw, dst); err != nil {
			return pluginList{}, true, fmt.Errorf("decode plugin list %q: %w", key, err)
		}
	}
	return l, ok, nil
}

// catalogEntries returns marketplace mkt's plugins in l, the installed list
// first, each once (installed if either list says so). Items of other
// marketplaces are skipped.
func catalogEntries(l pluginList, mkt string) []domain.CatalogEntry {
	var out []domain.CatalogEntry
	seen := map[string]int{}
	for _, it := range slices.Concat(l.Installed, l.Available) {
		idName, idMkt := domain.SplitPluginID(it.PluginID)
		name, m := cmp.Or(it.Name, idName), cmp.Or(it.MarketplaceName, idMkt, mkt)
		if name == "" || m != mkt {
			continue
		}
		if i, ok := seen[name]; ok {
			out[i].Installed = out[i].Installed || it.Installed
			continue
		}
		seen[name] = len(out)
		out = append(out, domain.CatalogEntry{Name: name, Marketplace: mkt, Version: it.Version, Installed: it.Installed})
	}
	return out
}

// List implements port.MarketplacePort.
func (p marketplacePort) List(context.Context) ([]domain.Marketplace, error) {
	return p.listMarketplaces()
}

// List implements port.PluginPort.
func (p pluginPort) List(context.Context) ([]domain.Plugin, error) {
	installed, err := p.installedPlugins()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Plugin, len(installed))
	for i, ip := range installed {
		out[i] = ip.Plugin
	}
	return out, nil
}

// Catalog lists the plugins each marketplace offers, in marketplace order:
// a local marketplace from its catalog file, a git one through the codex
// CLI. A marketplace of unknown type is skipped.
func (p pluginPort) Catalog(ctx context.Context) ([]domain.CatalogEntry, error) {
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
		var entries []domain.CatalogEntry
		switch {
		case m.Source.Type == domain.SourceLocal:
			entries, err = localCatalog(m, have)
		case isGit(m.Source):
			entries, err = p.cliCatalog(ctx, m.Name)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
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
