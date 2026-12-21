// Package apidto holds the HTTP API DTOs generated from api/openapi.yaml and the
// mapping between them and domain types. It may import only internal/domain.
package apidto

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// The mapping never masks or unmasks secrets: services decide that, and env
// and headers are copied exactly.

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func timeVal(p *time.Time) time.Time {
	if p == nil {
		return time.Time{}
	}
	return *p
}

func boolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func scopePtr(s domain.Scope) *Scope {
	if s == "" {
		return nil
	}
	v := Scope(s)
	return &v
}

// List maps a slice with f and never returns nil, so JSON encodes [] not null.
func List[D, T any](in []D, f func(D) T) []T {
	out := make([]T, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

// CapabilitiesToDTO flattens capabilities into a list sorted by kind then action.
func CapabilitiesToDTO(c domain.Capabilities) []Capability {
	out := []Capability{}
	for kind, actions := range c {
		for action, cp := range actions {
			dto := Capability{
				Kind:      ResourceKind(kind),
				Action:    Action(action),
				Supported: cp.Supported,
				Command:   strPtr(cp.Command),
				File:      strPtr(cp.File),
			}
			if cp.Via != "" {
				v := Via(cp.Via)
				dto.Via = &v
			}
			out = append(out, dto)
		}
	}
	slices.SortFunc(out, func(a, b Capability) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Action, b.Action))
	})
	return out
}

// ToolToDTO maps a tool. home is the home directory artio runs with
// (--home, else the user's), which DisplayDir abbreviates to ~.
func ToolToDTO(t domain.Tool, home string) Tool {
	return Tool{
		ID:           ToolID(t.ID),
		Name:         t.Name,
		ConfigDir:    t.ConfigDir,
		DisplayDir:   DisplayDir(t.ConfigDir, home),
		Binary:       t.Binary,
		Version:      t.Version,
		Detected:     t.Detected,
		Capabilities: CapabilitiesToDTO(t.Capabilities),
	}
}

// DisplayDir shows dir with home abbreviated to ~: home itself is "~" and a
// path inside it is "~/rest". The match is by whole path segments, so home
// /Users/al does not abbreviate /Users/alice. A path outside home, an empty
// or "/" home, and an empty dir are returned unchanged. It is for display
// only; the server does not expand a typed ~.
func DisplayDir(dir, home string) string {
	if dir == "" || home == "" {
		return dir
	}
	home = filepath.Clean(home)
	if home == string(filepath.Separator) {
		return dir
	}
	clean := filepath.Clean(dir)
	if clean == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(clean, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return dir
}

// MarketplaceSourceToDTO maps a source; an empty or unrecognised type becomes "unknown".
func MarketplaceSourceToDTO(s domain.MarketplaceSource) MarketplaceSource {
	typ := SourceTypeUnknown
	switch s.Type {
	case domain.SourceGitHub:
		typ = SourceTypeGithub
	case domain.SourceGit:
		typ = SourceTypeGit
	case domain.SourceURL:
		typ = SourceTypeURL
	case domain.SourceLocal:
		typ = SourceTypeLocal
	}
	return MarketplaceSource{Type: typ, Value: s.Value, Ref: strPtr(s.Ref)}
}

// MarketplaceSourceFromDTO maps a source; type "unknown" is rejected.
func MarketplaceSourceFromDTO(s MarketplaceSource) (domain.MarketplaceSource, error) {
	var typ domain.SourceType
	switch s.Type {
	case SourceTypeGithub:
		typ = domain.SourceGitHub
	case SourceTypeGit:
		typ = domain.SourceGit
	case SourceTypeURL:
		typ = domain.SourceURL
	case SourceTypeLocal:
		typ = domain.SourceLocal
	default:
		return domain.MarketplaceSource{}, fmt.Errorf("%w: marketplace source type %q", domain.ErrInvalidArgument, s.Type)
	}
	return domain.MarketplaceSource{Type: typ, Value: s.Value, Ref: strVal(s.Ref)}, nil
}

// MarketplaceToDTO maps a marketplace.
func MarketplaceToDTO(m domain.Marketplace) Marketplace {
	return Marketplace{
		Name:        m.Name,
		Source:      MarketplaceSourceToDTO(m.Source),
		Location:    m.Location,
		LastUpdated: timePtr(m.LastUpdated),
		AutoUpdate:  m.AutoUpdate,
		Scope:       Scope(m.Scope),
	}
}

// PluginToDTO maps a plugin.
func PluginToDTO(p domain.Plugin) Plugin {
	return Plugin{
		ID:          p.ID,
		Name:        p.Name,
		Marketplace: p.Marketplace,
		Version:     p.Version,
		CommitSHA:   p.CommitSHA,
		Source:      p.Source,
		Enabled:     boolPtr(p.Enabled),
		InstalledAt: timePtr(p.InstalledAt),
		UpdatedAt:   timePtr(p.UpdatedAt),
		Scope:       Scope(p.Scope),
		ReadOnly:    p.ReadOnly,
		Remote:      p.Remote,
	}
}

// CatalogEntryToDTO maps a catalog entry.
func CatalogEntryToDTO(e domain.CatalogEntry) CatalogEntry {
	return CatalogEntry{
		Name:        e.Name,
		Marketplace: e.Marketplace,
		Description: e.Description,
		Version:     e.Version,
		Category:    e.Category,
		Installed:   e.Installed,
	}
}

// SkillToDTO maps a skill.
func SkillToDTO(s domain.Skill) Skill {
	out := Skill{
		Name:        s.Name,
		Description: s.Description,
		Path:        s.Path,
		Target:      strPtr(s.Target),
		PluginID:    strPtr(s.PluginID),
		Origin:      SkillOrigin(s.Origin),
		Symlink:     s.Symlink,
		ReadOnly:    s.ReadOnly,
		Enabled:     boolPtr(s.Enabled),
		Scope:       Scope(s.Scope),
	}
	if s.Source != nil {
		out.Source = &SkillSource{Repo: s.Source.Repo, URL: s.Source.URL, Commit: s.Source.Commit}
	}
	if s.Usage != nil {
		out.Usage = &SkillUsage{Count: s.Usage.Count, LastUsedAt: s.Usage.LastUsed}
	}
	return out
}

// SkillDetailToDTO maps a skill with its SKILL.md.
func SkillDetailToDTO(d domain.SkillDetail) SkillDetail {
	s := SkillToDTO(d.Skill)
	fm := d.Frontmatter
	if fm == nil {
		fm = map[string]any{}
	}
	return SkillDetail{
		Name: s.Name, Description: s.Description, Path: s.Path, Target: s.Target,
		PluginID: s.PluginID, Origin: s.Origin, Source: s.Source, Symlink: s.Symlink,
		ReadOnly: s.ReadOnly, Enabled: s.Enabled, Scope: s.Scope, Usage: s.Usage,
		Frontmatter: fm,
		Body:        d.Body,
	}
}

// MCPServerToDTO maps an MCP server, copying env and headers exactly.
func MCPServerToDTO(s domain.MCPServer) McpServer {
	out := McpServer{
		Name:      s.Name,
		Transport: Transport(s.Transport),
		Command:   strPtr(s.Command),
		URL:       strPtr(s.URL),
		Enabled:   boolPtr(s.Enabled),
		Scope:     scopePtr(s.Scope),
	}
	if s.Args != nil {
		a := slices.Clone(s.Args)
		out.Args = &a
	}
	if s.Env != nil {
		e := cloneMap(s.Env)
		out.Env = &e
	}
	if s.Headers != nil {
		h := cloneMap(s.Headers)
		out.Headers = &h
	}
	if s.Extra != nil {
		x := cloneMap(s.Extra)
		out.Extra = &x
	}
	return out
}

func cloneMap[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// MCPServerFromDTO maps an MCP server; an unknown transport is rejected.
func MCPServerFromDTO(s McpServer) (domain.MCPServer, error) {
	switch domain.Transport(s.Transport) {
	case domain.TransportStdio, domain.TransportHTTP, domain.TransportSSE, domain.TransportWS:
	default:
		return domain.MCPServer{}, fmt.Errorf("%w: mcp server %q: unknown transport %q", domain.ErrInvalidArgument, s.Name, s.Transport)
	}
	out := domain.MCPServer{
		Name:      s.Name,
		Transport: domain.Transport(s.Transport),
		Command:   strVal(s.Command),
		URL:       strVal(s.URL),
		Enabled:   boolPtr(s.Enabled),
	}
	if s.Scope != nil {
		out.Scope = domain.Scope(*s.Scope)
	}
	if s.Args != nil {
		out.Args = slices.Clone(*s.Args)
	}
	if s.Env != nil {
		out.Env = cloneMap(*s.Env)
	}
	if s.Headers != nil {
		out.Headers = cloneMap(*s.Headers)
	}
	if s.Extra != nil {
		out.Extra = cloneMap(*s.Extra)
	}
	return out, nil
}

// OpResultToDTO maps an operation result.
func OpResultToDTO(r domain.OpResult) OpResult {
	cmds := make([][]string, 0, len(r.Commands))
	for _, c := range r.Commands {
		cmds = append(cmds, append([]string{}, c...))
	}
	out := OpResult{Commands: cmds, Output: r.Output, File: r.File, RestartHint: r.RestartHint}
	if len(r.Notes) > 0 {
		notes := slices.Clone(r.Notes)
		out.Notes = &notes
	}
	return out
}

// UpdateStatusToDTO maps one update status.
func UpdateStatusToDTO(u domain.UpdateStatus) UpdateStatus {
	return UpdateStatus{
		Tool:      ToolID(u.Tool),
		Kind:      ResourceKind(u.Kind),
		Ref:       u.Ref,
		Current:   u.Current,
		Latest:    u.Latest,
		State:     UpdateState(u.State),
		CheckedAt: timePtr(u.CheckedAt),
		Error:     strPtr(u.Error),
	}
}

// UpdateReportToDTO maps a report; stale comes from the service.
func UpdateReportToDTO(r domain.UpdateReport, stale bool) UpdateReport {
	return UpdateReport{
		CheckedAt: timePtr(r.CheckedAt),
		Stale:     stale,
		Items:     List(r.Items, UpdateStatusToDTO),
	}
}

// SettingsToDTO maps settings; path is the settings file location (read-only on the wire).
func SettingsToDTO(s domain.Settings, path string) Settings {
	tools := make(map[string]ToolOverride, len(s.Tools))
	for id, o := range s.Tools {
		tools[string(id)] = ToolOverride{ConfigDir: o.ConfigDir, Binary: o.Binary, Disabled: o.Disabled}
	}
	return Settings{
		Path:             strPtr(path),
		Port:             s.Port,
		UpdateStaleAfter: durationString(s.UpdateStaleAfter),
		CommandTimeout:   durationString(s.CommandTimeout),
		Tools:            tools,
	}
}

func durationString(d domain.Duration) string {
	b, _ := d.MarshalText() // never fails
	return string(b)
}

// SettingsFromDTO maps settings, ignoring the read-only path. Durations that
// do not parse return an error wrapping domain.ErrInvalidArgument.
func SettingsFromDTO(s Settings) (domain.Settings, error) {
	var stale, timeout domain.Duration
	if err := stale.UnmarshalText([]byte(s.UpdateStaleAfter)); err != nil {
		return domain.Settings{}, fmt.Errorf("updateStaleAfter: %w", err)
	}
	if err := timeout.UnmarshalText([]byte(s.CommandTimeout)); err != nil {
		return domain.Settings{}, fmt.Errorf("commandTimeout: %w", err)
	}
	tools := make(map[domain.ToolID]domain.ToolOverride, len(s.Tools))
	for id, o := range s.Tools {
		tools[domain.ToolID(id)] = domain.ToolOverride{ConfigDir: o.ConfigDir, Binary: o.Binary, Disabled: o.Disabled}
	}
	return domain.Settings{
		Port:             s.Port,
		UpdateStaleAfter: stale,
		CommandTimeout:   timeout,
		Tools:            tools,
	}, nil
}
