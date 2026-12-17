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
	st, _ := localPluginStatus(tool, p, root, m, manifest)
	return st
}

// localPluginStatus is LocalPluginStatus that also returns, when neither the
// manifest nor the entry declares a version, the plugin's directory in the
// marketplace, slash-separated and relative to root; "" otherwise.
func localPluginStatus(tool domain.ToolID, p domain.Plugin, root string, m MarketplaceManifest, manifest string) (domain.UpdateStatus, string) {
	st := domain.UpdateStatus{Tool: tool, Kind: domain.KindPlugin, Ref: p.ID, Current: p.Version, State: domain.StateUnknown}
	i := slices.IndexFunc(m.Plugins, func(e ManifestPlugin) bool { return e.Name == p.Name })
	if i < 0 {
		st.Error = fmt.Sprintf("not listed in marketplace %q", p.Marketplace)
		return st, ""
	}
	entry := m.Plugins[i]
	src := ClaudeSource(entry.Source)
	if src.Type != domain.SourceLocal {
		st.Error = "the marketplace entry's source is not a path inside the marketplace"
		return st, ""
	}
	dir, err := inRepoDir(m.PluginRoot, src.Value)
	if err != nil {
		st.Error = err.Error()
		return st, ""
	}
	rel := path.Join(dir, manifest)
	declared, err := localManifestVersion(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		st.Error = fmt.Sprintf("read %s in the marketplace: %v", rel, err)
		return st, ""
	}
	latest := firstVersion(declared, entry.Version)
	if latest == "" {
		st.Error = fmt.Sprintf("neither %s nor the marketplace entry declares a version", manifest)
		return st, dir
	}
	st.Latest = latest
	if st.State = compareVersions(st.Current, latest); st.State == domain.StateUnknown {
		st.Error = versionReason(st.Current, latest)
	}
	return st, ""
}

// unknownVersion is the version Claude Code records for a plugin from a
// local marketplace when neither its plugin.json nor its entry declares one.
const unknownVersion = "unknown"

// claudeLocalStatus compares a plugin kept in a local Claude-format
// marketplace r (a relative entry) the way Claude Code computes its version
// there: plugin.json's, then the entry's (see localPluginStatus). When
// neither declares one, Claude Code's update copies the plugin from the
// marketplace's folder again, so its installed copy at install, when known,
// is compared with that folder (settleLocalFiles).
func claudeLocalStatus(tool domain.ToolID, p domain.Plugin, install string, r remoteManifest) domain.UpdateStatus {
	st, dir := localPluginStatus(tool, p, r.root, r.manifest, pluginManifestPath)
	if dir != "" && install != "" {
		settleLocalFiles(&st, install, filepath.Join(r.root, filepath.FromSlash(dir)))
	}
	return st
}

// settleLocalFiles decides a plugin that declares no version by its files:
// up to date when its installed copy at install holds the same files as its
// folder dir in the marketplace, JSON files compared by their data; else
// available, naming the files that differ, since an update copies the folder
// again.
func settleLocalFiles(st *domain.UpdateStatus, install, dir string) {
	src, err := pluginFiles(dir, installedMaxFiles, installedMaxBytes)
	if err != nil {
		st.Error = "read the plugin's folder in the marketplace: " + err.Error()
		return
	}
	copied, err := pluginFiles(install, installedMaxFiles, installedMaxBytes)
	if err != nil {
		st.Error = "read the installed copy: " + err.Error()
		return
	}
	differ, jsons := diffFiles(src, copied)
	for _, p := range jsons {
		if !sameJSONFile(filepath.Join(dir, filepath.FromSlash(p)), filepath.Join(install, filepath.FromSlash(p))) {
			differ = append(differ, p)
		}
	}
	if len(differ) > 0 {
		slices.Sort(differ)
		st.State, st.Latest = domain.StateAvailable, unknownVersion
		st.Error = "installed copy differs from the plugin's folder in the marketplace: " + fileList(differ)
		return
	}
	st.State, st.Latest, st.Error = domain.StateUpToDate, st.Current, ""
}

// sameJSONFile reports whether the files a and b both read and hold the same
// JSON data (see CatalogDigest).
func sameJSONFile(a, b string) bool {
	x, errA := os.ReadFile(a) //nolint:gosec // G304: a file of a plugin's folder in its marketplace
	y, errB := os.ReadFile(b) //nolint:gosec // G304: a file of the plugin's installed copy
	return errA == nil && errB == nil && CatalogDigest(x) == CatalogDigest(y)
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
