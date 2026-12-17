package shared

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// LocalPluginStatus compares a plugin installed from a local marketplace with
// the version it declares there. A local marketplace is a directory on disk
// that is itself the newest copy of the plugins it lists, so a plugin's latest
// version is the one its manifest declares (manifest is where a plugin keeps
// it, such as ".codex-plugin/plugin.json"), else the one its entry in the
// catalog m lists; placeholders declare nothing. root is the marketplace's
// directory; the entry's source must be a path inside it, resolved as
// inRepoDir resolves it.
//
// The plugin is StateUnknown, with the reason, when m does not list it, when
// its source is not such a path, when its manifest cannot be read, and when
// neither declares a version.
func LocalPluginStatus(tool domain.ToolID, p domain.Plugin, root string, m MarketplaceManifest, manifest string) domain.UpdateStatus {
	st := domain.UpdateStatus{Tool: tool, Kind: domain.KindPlugin, Ref: p.ID, Current: p.Version, State: domain.StateUnknown}
	i := slices.IndexFunc(m.Plugins, func(e ManifestPlugin) bool { return e.Name == p.Name })
	if i < 0 {
		st.Error = fmt.Sprintf("not listed in marketplace %q", p.Marketplace)
		return st
	}
	entry := m.Plugins[i]
	src := ClaudeSource(entry.Source)
	if src.Type != domain.SourceLocal {
		st.Error = "the marketplace entry's source is not a path inside the marketplace"
		return st
	}
	dir, err := inRepoDir(m.PluginRoot, src.Value)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	rel := path.Join(dir, manifest)
	declared, err := localManifestVersion(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		st.Error = fmt.Sprintf("read %s in the marketplace: %v", rel, err)
		return st
	}
	latest := firstVersion(declared, entry.Version)
	if latest == "" {
		st.Error = fmt.Sprintf("neither %s nor the marketplace entry declares a version", manifest)
		return st
	}
	st.Latest = latest
	if st.State = compareVersions(st.Current, latest); st.State == domain.StateUnknown {
		st.Error = versionReason(st.Current, latest)
	}
	return st
}

// localManifestVersion returns the version the plugin manifest at p declares,
// trimmed: "" when there is no manifest. An error from the file system is its
// cause alone, for the caller to name the file.
func localManifestVersion(p string) (string, error) {
	data, err := os.ReadFile(p) //nolint:gosec // G304: a plugin manifest in a marketplace the tool is configured with
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		return "", pe.Err
	}
	if err != nil {
		return "", err
	}
	return manifestVersion(fileResult{data: data})
}
