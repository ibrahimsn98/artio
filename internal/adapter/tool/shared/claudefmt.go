package shared

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

// installedPluginsVersion is the installed_plugins.json schema artio reads.
const installedPluginsVersion = 2

// InstalledEntry is one install of a plugin in installed_plugins.json (v2),
// the format Claude Code and OMP share.
type InstalledEntry struct {
	Scope        string
	InstallPath  string
	Version      string
	GitCommitSha string
	InstalledAt  time.Time
	LastUpdated  time.Time
}

type installedPluginsFile struct {
	Version *int `json:"version"`
	Plugins map[string][]struct {
		Scope        string `json:"scope"`
		InstallPath  string `json:"installPath"`
		Version      string `json:"version"`
		GitCommitSha string `json:"gitCommitSha"`
		InstalledAt  string `json:"installedAt"`
		LastUpdated  string `json:"lastUpdated"`
	} `json:"plugins"`
}

// ParseInstalledPlugins parses installed_plugins.json, keyed by plugin ID.
// Only "version": 2 is accepted; anything else, like invalid JSON, gives a
// *fsx.ParseError naming path. A timestamp that does not parse is left zero.
func ParseInstalledPlugins(b []byte, path string) (map[string][]InstalledEntry, error) {
	var f installedPluginsFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, &fsx.ParseError{Path: path, Err: err}
	}
	if f.Version == nil || *f.Version != installedPluginsVersion {
		got := "none"
		if f.Version != nil {
			got = fmt.Sprint(*f.Version)
		}
		return nil, &fsx.ParseError{Path: path, Err: fmt.Errorf("unsupported version %s, want %d", got, installedPluginsVersion)}
	}
	out := make(map[string][]InstalledEntry, len(f.Plugins))
	for id, entries := range f.Plugins {
		list := make([]InstalledEntry, len(entries))
		for i, e := range entries {
			list[i] = InstalledEntry{
				Scope: e.Scope, InstallPath: e.InstallPath, Version: e.Version, GitCommitSha: e.GitCommitSha,
				InstalledAt: ParseTime(e.InstalledAt), LastUpdated: ParseTime(e.LastUpdated),
			}
		}
		out[id] = list
	}
	return out, nil
}

// ManifestPlugin is a plugin entry of a Claude-format marketplace.json.
type ManifestPlugin struct {
	Name        string
	Description string
	Version     string
	Category    string
	// Source is the raw "source" value; see ClaudeSource.
	Source json.RawMessage
}

// MarketplaceManifest is a Claude-format .claude-plugin/marketplace.json.
type MarketplaceManifest struct {
	Name string
	// PluginRoot is metadata.pluginRoot: the directory a plugin source that
	// is a bare name resolves under, "" when unset. A source starting with
	// "./" resolves from the marketplace root instead.
	PluginRoot string
	Plugins    []ManifestPlugin
}

type manifestFile struct {
	Name     string `json:"name"`
	Metadata struct {
		PluginRoot string `json:"pluginRoot"`
	} `json:"metadata"`
	Plugins []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Version     string          `json:"version"`
		Category    string          `json:"category"`
		Source      json.RawMessage `json:"source"`
	} `json:"plugins"`
}

// ParseMarketplaceManifest parses a Claude-format marketplace.json.
func ParseMarketplaceManifest(b []byte) (MarketplaceManifest, error) {
	var f manifestFile
	if err := json.Unmarshal(b, &f); err != nil {
		return MarketplaceManifest{}, fmt.Errorf("parse marketplace manifest: %w", err)
	}
	m := MarketplaceManifest{
		Name: f.Name, PluginRoot: strings.TrimSpace(f.Metadata.PluginRoot), Plugins: make([]ManifestPlugin, len(f.Plugins)),
	}
	for i, p := range f.Plugins {
		m.Plugins[i] = ManifestPlugin{
			Name: p.Name, Description: p.Description, Version: p.Version, Category: p.Category, Source: p.Source,
		}
	}
	return m, nil
}

// claudeSourceObject is the object form of a Claude "source" value.
type claudeSourceObject struct {
	Source string `json:"source"`
	Repo   string `json:"repo"`
	URL    string `json:"url"`
	Path   string `json:"path"`
	Ref    string `json:"ref"`
	SHA    string `json:"sha"` // a pinned commit (plugin sources)
}

func parseClaudeSource(raw json.RawMessage) (claudeSourceObject, bool) {
	var path *string // nil for a JSON null, which is no source
	if err := json.Unmarshal(raw, &path); err == nil {
		if path == nil {
			return claudeSourceObject{}, false
		}
		return claudeSourceObject{Source: "local", Path: *path}, true
	}
	var o claudeSourceObject
	if err := json.Unmarshal(raw, &o); err != nil {
		return claudeSourceObject{}, false
	}
	return o, true
}

// ClaudeSource converts a Claude "source" value, as found in
// known_marketplaces.json and in marketplace.json plugin entries:
//   - {"source":"github","repo":"owner/repo"} gives SourceGitHub;
//   - {"source":"git"|"git-subdir","url":...} gives SourceGit;
//   - {"source":"url","url":...} gives SourceURL;
//   - {"source":"directory"|"local"|"file","path":...} and a bare path
//     string (a plugin inside the marketplace) give SourceLocal.
//
// "ref" is kept. Other and malformed values give the zero source.
func ClaudeSource(raw json.RawMessage) domain.MarketplaceSource {
	o, ok := parseClaudeSource(raw)
	if !ok {
		return domain.MarketplaceSource{}
	}
	switch o.Source {
	case "github":
		return domain.MarketplaceSource{Type: domain.SourceGitHub, Value: o.Repo, Ref: o.Ref}
	case "git", "git-subdir":
		return domain.MarketplaceSource{Type: domain.SourceGit, Value: o.URL, Ref: o.Ref}
	case "url":
		return domain.MarketplaceSource{Type: domain.SourceURL, Value: o.URL, Ref: o.Ref}
	case "directory", "local", "file":
		return domain.MarketplaceSource{Type: domain.SourceLocal, Value: o.Path}
	}
	return domain.MarketplaceSource{}
}

// SourceArg renders s as the argument tool CLIs take for "marketplace add":
// "owner/repo" for GitHub, the URL for git and url sources, the path for
// local ones, and "" for anything else.
func SourceArg(s domain.MarketplaceSource) string {
	switch s.Type {
	case domain.SourceGitHub, domain.SourceGit, domain.SourceURL, domain.SourceLocal:
		return s.Value
	}
	return ""
}

// SplitPluginID splits "name@marketplace" on the last "@". An ID without
// one, or whose only "@" starts it (an npm scope), has no marketplace.
func SplitPluginID(id string) (name, marketplace string) {
	i := strings.LastIndex(id, "@")
	if i <= 0 {
		return id, ""
	}
	return id[:i], id[i+1:]
}
