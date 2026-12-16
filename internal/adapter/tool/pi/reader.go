package pi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

// parseDoc reads and parses the JSON file at path; ok is false for a
// missing file. Invalid JSON gives a *fsx.ParseError naming path.
func parseDoc(path string) (doc *jsonedit.Doc, ok bool, err error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: Pi's own files
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	doc, err = jsonedit.Parse(b)
	if err != nil {
		return nil, false, &fsx.ParseError{Path: path, Err: err}
	}
	return doc, true, nil
}

// packageSource returns the source a packages entry names: the string
// itself (a form the docs do not show, read anyway) or the "source" of an
// object. "" means the entry names nothing artio can manage.
func packageSource(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var obj struct {
		Source json.RawMessage `json:"source"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	_ = json.Unmarshal(obj.Source, &s)
	return s
}

// splitSource splits a package source into the name to show and, for an
// npm source, its version pin: "npm:@foo/pi-tools@1.0.0" is "@foo/pi-tools"
// and "1.0.0". Git sources, URLs and local paths have no pin and are their
// own name.
func splitSource(source string) (name, pin string) {
	spec, ok := strings.CutPrefix(source, "npm:")
	if !ok {
		return source, ""
	}
	if i := strings.LastIndex(spec, "@"); i > 0 {
		return spec[:i], spec[i+1:]
	}
	return spec, ""
}

// listPlugins returns settings.json#packages in file order. An entry
// without a usable source is skipped; a missing file or key gives none.
func (a *Adapter) listPlugins() ([]domain.Plugin, error) {
	doc, ok, err := parseDoc(a.settingsPath())
	if err != nil || !ok {
		return nil, err
	}
	var entries []json.RawMessage
	if _, err := doc.Get(jsonedit.Pointer("packages"), &entries); err != nil {
		return nil, &fsx.ParseError{Path: a.settingsPath(), Err: err}
	}
	var out []domain.Plugin
	for _, raw := range entries {
		src := packageSource(raw)
		if src == "" {
			continue
		}
		name, pin := splitSource(src)
		out = append(out, domain.Plugin{ID: src, Name: name, Source: src, Version: pin, Scope: domain.ScopeUser})
	}
	return out, nil
}

// listSkills returns the skills in <ConfigDir>/skills; one linked from
// ~/.agents/skills is a shared-installer skill. ~/.agents/skills itself is
// not listed: the shared view owns it.
func (a *Adapter) listSkills() ([]domain.Skill, error) {
	user, err := shared.ScanSkills(a.skillsDir(), shared.ScanOptions{SkipDot: true})
	if err != nil {
		return nil, err
	}
	lock, err := shared.LoadSkillLock(a.o.Home)
	if err != nil {
		return nil, err
	}
	return shared.AnnotateShared(user, lock, shared.AgentsSkillsDir(a.o.Home)), nil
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

// streamableHTTP is the mcp.json "type" of an HTTP server that Pi reaches
// with the streamable-http transport. artio has no such transport: it is
// HTTP, with the exact type kept in Extra["type"] so that a write puts it
// back.
const streamableHTTP = "streamable-http"

// mcpFromPi converts one mcp.json server. Pi's keys are Claude's plus
// "enabled" (moved out of Extra into Enabled); cwd, timeout, oauth and auth
// stay in Extra. A "streamable-http" type reads as HTTP.
func mcpFromPi(name string, raw map[string]any) domain.MCPServer {
	s := shared.MCPFromClaudeJSON(name, raw)
	if v, ok := s.Extra["enabled"].(bool); ok {
		s.Enabled = &v
		delete(s.Extra, "enabled")
	}
	if s.Transport == streamableHTTP {
		s.Transport = domain.TransportHTTP
		if s.Extra == nil {
			s.Extra = map[string]any{}
		}
		s.Extra["type"] = streamableHTTP
	}
	if len(s.Extra) == 0 {
		s.Extra = nil
	}
	return s
}

// listMCP returns the servers in mcp.json#mcpServers, sorted by name. A
// missing file or key gives no servers.
func (a *Adapter) listMCP() ([]domain.MCPServer, error) {
	doc, ok, err := parseDoc(a.mcpPath())
	if err != nil || !ok {
		return nil, err
	}
	var servers map[string]map[string]any
	if _, err := doc.Get(jsonedit.Pointer("mcpServers"), &servers); err != nil {
		return nil, &fsx.ParseError{Path: a.mcpPath(), Err: err}
	}
	out := make([]domain.MCPServer, 0, len(servers))
	for name, raw := range servers {
		out = append(out, mcpFromPi(name, raw))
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
		return domain.MCPServer{}, a.notFound(name)
	}
	return servers[i], nil
}

func (a *Adapter) notFound(name string) error {
	return fmt.Errorf("%w: mcp server %q in %s", domain.ErrNotFound, name, a.mcpPath())
}

// List implements port.PluginPort.
func (p pluginPort) List(context.Context) ([]domain.Plugin, error) { return p.listPlugins() }

// Catalog returns nothing: Pi has no marketplaces to offer plugins.
func (pluginPort) Catalog(context.Context) ([]domain.CatalogEntry, error) { return nil, nil }

// List implements port.SkillPort.
func (p skillPort) List(context.Context) ([]domain.Skill, error) { return p.listSkills() }

// Get returns a skill with its parsed SKILL.md.
func (p skillPort) Get(_ context.Context, name string) (domain.SkillDetail, error) {
	s, err := p.findSkill(name)
	if err != nil {
		return domain.SkillDetail{}, err
	}
	return shared.SkillDetailOf(s)
}

// List implements port.MCPPort.
func (p mcpPort) List(context.Context) ([]domain.MCPServer, error) { return p.listMCP() }

// Get returns one server, unmasked.
func (p mcpPort) Get(_ context.Context, name string) (domain.MCPServer, error) {
	return p.getMCP(name)
}
