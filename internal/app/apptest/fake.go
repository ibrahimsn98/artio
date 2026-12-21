// Package apptest provides in-memory fakes of the application ports for
// service, CLI and HTTP tests.
//
// Every fake is safe for concurrent use, records calls as "<Method> <arg>"
// strings, and returns Err[method] when set. Tests must read recorded calls
// through CallLog() when goroutines may still be running; the exported Calls
// field is only safe to read in sequential tests. Values handed out and taken
// in are deep-copied, so callers never share mutable state with a fake.
package apptest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

var (
	_ port.ToolAdapter     = (*FakeAdapter)(nil)
	_ port.MarketplacePort = (*FakeMarketplaces)(nil)
	_ port.PluginPort      = (*FakePlugins)(nil)
	_ port.SkillPort       = (*FakeSkills)(nil)
	_ port.MCPPort         = (*FakeMCP)(nil)
	_ port.UpdatePort      = (*FakeUpdates)(nil)
	_ port.SettingsStore   = (*FakeSettingsStore)(nil)
	_ port.UpdateCache     = (*FakeUpdateCache)(nil)
	_ port.Clock           = FixedClock{}
)

// record appends a call and returns the injected error for method, if any.
// The caller must hold the fake's lock.
func record(calls *[]string, errs map[string]error, method, arg string) error {
	if arg == "" {
		*calls = append(*calls, method)
	} else {
		*calls = append(*calls, method+" "+arg)
	}
	return errs[method]
}

func cloneBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}

func cloneMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return nil
	}
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneServer(s domain.MCPServer) domain.MCPServer {
	s.Args = slices.Clone(s.Args)
	s.Env = cloneMap(s.Env)
	s.Headers = cloneMap(s.Headers)
	s.Extra = cloneMap(s.Extra)
	s.Enabled = cloneBool(s.Enabled)
	return s
}

func clonePlugin(p domain.Plugin) domain.Plugin {
	p.Enabled = cloneBool(p.Enabled)
	return p
}

func cloneSkill(s domain.SkillDetail) domain.SkillDetail {
	s.Enabled = cloneBool(s.Enabled)
	if s.Source != nil {
		src := *s.Source
		s.Source = &src
	}
	s.Frontmatter = cloneMap(s.Frontmatter)
	return s
}

func okResult(method, arg string) domain.OpResult {
	return domain.OpResult{Commands: [][]string{{"fake", method, arg}}}
}

func notFound(kind, name string) error {
	return fmt.Errorf("%s %q: %w", kind, name, domain.ErrNotFound)
}

// FakeAdapter is a port.ToolAdapter whose ports are plain fields; a nil field
// means the tool lacks that resource.
type FakeAdapter struct {
	Tool             domain.Tool
	InfoErr          error
	MarketplacesPort *FakeMarketplaces
	PluginsPort      *FakePlugins
	SkillsPort       *FakeSkills
	MCPPort          *FakeMCP
	UpdatesPort      *FakeUpdates
}

// ID returns Tool.ID.
func (a *FakeAdapter) ID() domain.ToolID { return a.Tool.ID }

// Info returns Tool, or InfoErr when set.
func (a *FakeAdapter) Info(context.Context) (domain.Tool, error) {
	if a.InfoErr != nil {
		return domain.Tool{}, a.InfoErr
	}
	return a.Tool, nil
}

// Marketplaces returns the marketplace port, or an untyped nil.
func (a *FakeAdapter) Marketplaces() port.MarketplacePort {
	if a.MarketplacesPort == nil {
		return nil
	}
	return a.MarketplacesPort
}

// Plugins returns the plugin port, or an untyped nil.
func (a *FakeAdapter) Plugins() port.PluginPort {
	if a.PluginsPort == nil {
		return nil
	}
	return a.PluginsPort
}

// Skills returns the skill port, or an untyped nil.
func (a *FakeAdapter) Skills() port.SkillPort {
	if a.SkillsPort == nil {
		return nil
	}
	return a.SkillsPort
}

// MCP returns the MCP port, or an untyped nil.
func (a *FakeAdapter) MCP() port.MCPPort {
	if a.MCPPort == nil {
		return nil
	}
	return a.MCPPort
}

// Updates returns the update port, or an untyped nil.
func (a *FakeAdapter) Updates() port.UpdatePort {
	if a.UpdatesPort == nil {
		return nil
	}
	return a.UpdatesPort
}

// FakeMarketplaces is an in-memory port.MarketplacePort.
type FakeMarketplaces struct {
	mu           sync.Mutex
	Marketplaces []domain.Marketplace
	Calls        []string
	Err          map[string]error
	// KeepSource makes SetSource succeed without changing the source, like a
	// tool that went on listing the old one.
	KeepSource bool
}

// List returns a copy of the marketplaces.
func (f *FakeMarketplaces) List(context.Context) ([]domain.Marketplace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "List", ""); err != nil {
		return nil, err
	}
	return slices.Clone(f.Marketplaces), nil
}

// Add registers a marketplace named after the source value.
func (f *FakeMarketplaces) Add(_ context.Context, src domain.MarketplaceSource) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Add", src.Value); err != nil {
		return domain.OpResult{}, err
	}
	f.Marketplaces = append(f.Marketplaces, domain.Marketplace{Name: src.Value, Source: src})
	return okResult("Add", src.Value), nil
}

// Remove deletes a marketplace by name.
func (f *FakeMarketplaces) Remove(_ context.Context, name string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Remove", name); err != nil {
		return domain.OpResult{}, err
	}
	i := slices.IndexFunc(f.Marketplaces, func(m domain.Marketplace) bool { return m.Name == name })
	if i < 0 {
		return domain.OpResult{}, notFound("marketplace", name)
	}
	f.Marketplaces = slices.Delete(f.Marketplaces, i, i+1)
	return okResult("Remove", name), nil
}

// Update records the call.
func (f *FakeMarketplaces) Update(_ context.Context, name string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Update", name); err != nil {
		return domain.OpResult{}, err
	}
	if !slices.ContainsFunc(f.Marketplaces, func(m domain.Marketplace) bool { return m.Name == name }) {
		return domain.OpResult{}, notFound("marketplace", name)
	}
	return okResult("Update", name), nil
}

// SetSource moves a marketplace to src, unless KeepSource is set.
func (f *FakeMarketplaces) SetSource(_ context.Context, name string, src domain.MarketplaceSource) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "SetSource", name); err != nil {
		return domain.OpResult{}, err
	}
	i := slices.IndexFunc(f.Marketplaces, func(m domain.Marketplace) bool { return m.Name == name })
	if i < 0 {
		return domain.OpResult{}, notFound("marketplace", name)
	}
	if !f.KeepSource {
		f.Marketplaces[i].Source = src
	}
	return okResult("SetSource", name), nil
}

// FakePlugins is an in-memory port.PluginPort.
type FakePlugins struct {
	mu             sync.Mutex
	Plugins        []domain.Plugin
	CatalogEntries []domain.CatalogEntry
	Calls          []string
	Err            map[string]error
}

// List returns a copy of the installed plugins.
func (f *FakePlugins) List(context.Context) ([]domain.Plugin, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "List", ""); err != nil {
		return nil, err
	}
	out := make([]domain.Plugin, len(f.Plugins))
	for i, p := range f.Plugins {
		out[i] = clonePlugin(p)
	}
	return out, nil
}

// Catalog returns a copy of CatalogEntries.
func (f *FakePlugins) Catalog(context.Context) ([]domain.CatalogEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Catalog", ""); err != nil {
		return nil, err
	}
	return slices.Clone(f.CatalogEntries), nil
}

// Install adds a plugin with the given id.
func (f *FakePlugins) Install(_ context.Context, id string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Install", id); err != nil {
		return domain.OpResult{}, err
	}
	if slices.ContainsFunc(f.Plugins, func(p domain.Plugin) bool { return p.ID == id }) {
		return domain.OpResult{}, fmt.Errorf("plugin %q: %w", id, domain.ErrConflict)
	}
	enabled := true
	f.Plugins = append(f.Plugins, domain.Plugin{ID: id, Name: id, Enabled: &enabled})
	return okResult("Install", id), nil
}

// Uninstall removes a plugin by id.
func (f *FakePlugins) Uninstall(_ context.Context, id string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Uninstall", id); err != nil {
		return domain.OpResult{}, err
	}
	i := slices.IndexFunc(f.Plugins, func(p domain.Plugin) bool { return p.ID == id })
	if i < 0 {
		return domain.OpResult{}, notFound("plugin", id)
	}
	f.Plugins = slices.Delete(f.Plugins, i, i+1)
	return okResult("Uninstall", id), nil
}

// SetEnabled sets a plugin's enabled state.
func (f *FakePlugins) SetEnabled(_ context.Context, id string, enabled bool) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "SetEnabled", fmt.Sprintf("%s %t", id, enabled)); err != nil {
		return domain.OpResult{}, err
	}
	i := slices.IndexFunc(f.Plugins, func(p domain.Plugin) bool { return p.ID == id })
	if i < 0 {
		return domain.OpResult{}, notFound("plugin", id)
	}
	f.Plugins[i].Enabled = cloneBool(&enabled)
	return okResult("SetEnabled", id), nil
}

// Update records the call.
func (f *FakePlugins) Update(_ context.Context, id string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Update", id); err != nil {
		return domain.OpResult{}, err
	}
	if !slices.ContainsFunc(f.Plugins, func(p domain.Plugin) bool { return p.ID == id }) {
		return domain.OpResult{}, notFound("plugin", id)
	}
	return okResult("Update", id), nil
}

// FakeSkills is an in-memory port.SkillPort.
type FakeSkills struct {
	mu     sync.Mutex
	Skills []domain.SkillDetail
	Calls  []string
	Err    map[string]error
}

// List returns the skills without their bodies.
func (f *FakeSkills) List(context.Context) ([]domain.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "List", ""); err != nil {
		return nil, err
	}
	out := make([]domain.Skill, 0, len(f.Skills))
	for _, s := range f.Skills {
		out = append(out, cloneSkill(s).Skill)
	}
	return out, nil
}

// Get returns a skill by name.
func (f *FakeSkills) Get(_ context.Context, name string) (domain.SkillDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Get", name); err != nil {
		return domain.SkillDetail{}, err
	}
	for _, s := range f.Skills {
		if s.Name == name {
			return cloneSkill(s), nil
		}
	}
	return domain.SkillDetail{}, notFound("skill", name)
}

// Delete removes a skill by name.
func (f *FakeSkills) Delete(_ context.Context, name string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Delete", name); err != nil {
		return domain.OpResult{}, err
	}
	i := slices.IndexFunc(f.Skills, func(s domain.SkillDetail) bool { return s.Name == name })
	if i < 0 {
		return domain.OpResult{}, notFound("skill", name)
	}
	f.Skills = slices.Delete(f.Skills, i, i+1)
	return okResult("Delete", name), nil
}

// Update records the call.
func (f *FakeSkills) Update(_ context.Context, name string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Update", name); err != nil {
		return domain.OpResult{}, err
	}
	if !slices.ContainsFunc(f.Skills, func(s domain.SkillDetail) bool { return s.Name == name }) {
		return domain.OpResult{}, notFound("skill", name)
	}
	return okResult("Update", name), nil
}

// FakeMCP is an in-memory port.MCPPort holding unmasked values.
type FakeMCP struct {
	mu      sync.Mutex
	Servers []domain.MCPServer
	Calls   []string
	Err     map[string]error
}

func (f *FakeMCP) index(name string) int {
	return slices.IndexFunc(f.Servers, func(s domain.MCPServer) bool { return s.Name == name })
}

// List returns a copy of the servers.
func (f *FakeMCP) List(context.Context) ([]domain.MCPServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "List", ""); err != nil {
		return nil, err
	}
	return cloneServers(f.Servers), nil
}

// Get returns a server by name.
func (f *FakeMCP) Get(_ context.Context, name string) (domain.MCPServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Get", name); err != nil {
		return domain.MCPServer{}, err
	}
	i := f.index(name)
	if i < 0 {
		return domain.MCPServer{}, notFound("mcp server", name)
	}
	return cloneServer(f.Servers[i]), nil
}

// Add stores a new server; an existing name is ErrConflict.
func (f *FakeMCP) Add(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Add", s.Name); err != nil {
		return domain.OpResult{}, err
	}
	if f.index(s.Name) >= 0 {
		return domain.OpResult{}, fmt.Errorf("mcp server %q: %w", s.Name, domain.ErrConflict)
	}
	f.Servers = append(f.Servers, cloneServer(s))
	return okResult("Add", s.Name), nil
}

// Update replaces a server by name.
func (f *FakeMCP) Update(_ context.Context, s domain.MCPServer) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Update", s.Name); err != nil {
		return domain.OpResult{}, err
	}
	i := f.index(s.Name)
	if i < 0 {
		return domain.OpResult{}, notFound("mcp server", s.Name)
	}
	f.Servers[i] = cloneServer(s)
	return okResult("Update", s.Name), nil
}

// Remove deletes a server by name.
func (f *FakeMCP) Remove(_ context.Context, name string) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Remove", name); err != nil {
		return domain.OpResult{}, err
	}
	i := f.index(name)
	if i < 0 {
		return domain.OpResult{}, notFound("mcp server", name)
	}
	f.Servers = slices.Delete(f.Servers, i, i+1)
	return okResult("Remove", name), nil
}

// SetEnabled sets a server's enabled state.
func (f *FakeMCP) SetEnabled(_ context.Context, name string, enabled bool) (domain.OpResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "SetEnabled", fmt.Sprintf("%s %t", name, enabled)); err != nil {
		return domain.OpResult{}, err
	}
	i := f.index(name)
	if i < 0 {
		return domain.OpResult{}, notFound("mcp server", name)
	}
	f.Servers[i].Enabled = cloneBool(&enabled)
	return okResult("SetEnabled", name), nil
}

// FakeUpdates is an in-memory port.UpdatePort.
type FakeUpdates struct {
	mu       sync.Mutex
	Statuses []domain.UpdateStatus
	Calls    []string
	Err      map[string]error
}

// Check returns a copy of Statuses.
func (f *FakeUpdates) Check(context.Context) ([]domain.UpdateStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Check", ""); err != nil {
		return nil, err
	}
	return slices.Clone(f.Statuses), nil
}

// FakeSettingsStore is an in-memory port.SettingsStore.
type FakeSettingsStore struct {
	mu       sync.Mutex
	Settings domain.Settings
	FilePath string
	Calls    []string
	Err      map[string]error
}

// Load returns the stored settings.
func (f *FakeSettingsStore) Load(context.Context) (domain.Settings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Load", ""); err != nil {
		return domain.Settings{}, err
	}
	return f.Settings, nil
}

// Save stores s.
func (f *FakeSettingsStore) Save(_ context.Context, s domain.Settings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Save", ""); err != nil {
		return err
	}
	f.Settings = s
	return nil
}

// Path returns FilePath.
func (f *FakeSettingsStore) Path() string { return f.FilePath }

// FakeUpdateCache is an in-memory port.UpdateCache.
type FakeUpdateCache struct {
	mu     sync.Mutex
	Report domain.UpdateReport
	Calls  []string
	Err    map[string]error
}

// Load returns the cached report.
func (f *FakeUpdateCache) Load(context.Context) (domain.UpdateReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Load", ""); err != nil {
		return domain.UpdateReport{}, err
	}
	return f.Report, nil
}

// Save stores r.
func (f *FakeUpdateCache) Save(_ context.Context, r domain.UpdateReport) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := record(&f.Calls, f.Err, "Save", ""); err != nil {
		return err
	}
	f.Report = r
	return nil
}

// FixedClock is a port.Clock that always returns T.
type FixedClock struct{ T time.Time }

// Now returns T.
func (c FixedClock) Now() time.Time { return c.T }

// CallLog returns a copy of the recorded calls.
func (f *FakeMarketplaces) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

// CallLog returns a copy of the recorded calls.
func (f *FakePlugins) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

// CallLog returns a copy of the recorded calls.
func (f *FakeSkills) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

// CallLog returns a copy of the recorded calls.
func (f *FakeMCP) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

// CallLog returns a copy of the recorded calls.
func (f *FakeUpdates) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

// CallLog returns a copy of the recorded calls.
func (f *FakeSettingsStore) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

// CallLog returns a copy of the recorded calls.
func (f *FakeUpdateCache) CallLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}

func cloneServers(in []domain.MCPServer) []domain.MCPServer {
	out := make([]domain.MCPServer, len(in))
	for i, s := range in {
		out[i] = cloneServer(s)
	}
	return out
}
