package shared

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// updateParallelism bounds concurrent remote calls within one check.
const updateParallelism = 4

var errNoRemote = errors.New("no remote client configured for update checks")

// gitRef is a remote ref to resolve with LsRemote.
type gitRef struct{ url, ref string }

// refResult is the outcome of one LsRemote.
type refResult struct {
	sha string
	err error
}

// fileRef is a file to read from a remote repository at a ref.
type fileRef struct{ url, ref, root, path string }

// fileResult is the outcome of one FetchFile.
type fileResult struct {
	data []byte
	sha  string // the commit read, also set when the file is missing there
	err  error
}

// resolveAll calls f once per distinct key, at most updateParallelism at a
// time, and returns the results by key.
func resolveAll[K comparable, V any](keys []K, f func(K) V) map[K]V {
	seen := make(map[K]bool, len(keys))
	var uniq []K
	for _, k := range keys {
		if !seen[k] {
			seen[k] = true
			uniq = append(uniq, k)
		}
	}
	results := make([]V, len(uniq))
	var g errgroup.Group
	g.SetLimit(updateParallelism)
	for i, k := range uniq {
		g.Go(func() error {
			results[i] = f(k)
			return nil
		})
	}
	_ = g.Wait()
	out := make(map[K]V, len(uniq))
	for i, k := range uniq {
		out[k] = results[i]
	}
	return out
}

// lsRemoteAll resolves each distinct ref once, at most updateParallelism at
// a time.
func lsRemoteAll(ctx context.Context, r Remote, refs []gitRef) map[gitRef]refResult {
	return resolveAll(refs, func(k gitRef) refResult {
		sha, err := r.LsRemote(ctx, k.url, k.ref)
		return refResult{sha: sha, err: err}
	})
}

// fetchFileAll reads each distinct file once, at most updateParallelism at
// a time.
func fetchFileAll(ctx context.Context, r Remote, files []fileRef) map[fileRef]fileResult {
	return resolveAll(files, func(k fileRef) fileResult {
		data, sha, err := r.FetchFile(ctx, k.url, k.ref, k.root, k.path)
		return fileResult{data: data, sha: sha, err: err}
	})
}

// sameCommit reports whether two commit ids name the same commit, allowing
// one to be an abbreviation (7+ hex digits) of the other.
func sameCommit(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return a == b || (len(a) >= 7 && strings.HasPrefix(b, a))
}

// commitState compares an installed commit with the upstream one.
func commitState(current, latest string) domain.UpdateState {
	switch {
	case current == "" || latest == "":
		return domain.StateUnknown
	case sameCommit(current, latest):
		return domain.StateUpToDate
	default:
		return domain.StateAvailable
	}
}

// commitReason explains a StateUnknown from commitState: which side has no
// commit. It is "" when both do.
func commitReason(current, latest string) string {
	switch {
	case current == "":
		return "no installed commit is recorded"
	case latest == "":
		return "the upstream reported no commit"
	}
	return ""
}

// versionReason explains why compareVersions could not order current and
// latest.
func versionReason(current, latest string) string {
	current, latest = strings.TrimSpace(current), strings.TrimSpace(latest)
	switch cur, lat := isPlaceholderVersion(current), isPlaceholderVersion(latest); {
	case cur && lat:
		return "no version to compare"
	case cur:
		return "the installed version is unknown"
	case lat:
		return "the marketplace lists no version"
	}
	return fmt.Sprintf("versions %q and %q cannot be compared", current, latest)
}

// UnpinnedReason explains why an npm package without an exact version pin
// is StateUnknown; then says what follows from it for the tool.
func UnpinnedReason(pin, then string) string {
	what := "not pinned to a version"
	if pin != "" {
		what = fmt.Sprintf("pinned to %q, not an exact version", pin)
	}
	return what + "; " + then
}

// NPMLatestReason explains an exact pin and npm's latest version that
// SemverState cannot order.
func NPMLatestReason(pin, latest string) string {
	return fmt.Sprintf("npm's latest version %q cannot be compared with %q", latest, pin)
}

// CheckSharedSkills checks each domain.OriginShared skill by comparing the
// commit the skill lock records with the upstream HEAD (one LsRemote per
// repository). Other skills are skipped. A skill without a recorded
// upstream, or whose upstream cannot be reached, is StateUnknown with Error;
// so is one whose lock entry records no commit.
func CheckSharedSkills(ctx context.Context, o Options, skills []domain.Skill, tool domain.ToolID) []domain.UpdateStatus {
	var out []domain.UpdateStatus
	var pending []int // indexes into out awaiting their upstream head
	var refs []gitRef
	for _, s := range skills {
		if s.Origin != domain.OriginShared {
			continue
		}
		st := domain.UpdateStatus{Tool: tool, Kind: domain.KindSkill, Ref: s.Name, State: domain.StateUnknown}
		switch {
		case s.Source == nil || s.Source.URL == "":
			st.Error = "no upstream recorded in the skill lock file"
		case o.Remote == nil:
			st.Current, st.Error = s.Source.Commit, errNoRemote.Error()
		default:
			st.Current = s.Source.Commit
			pending = append(pending, len(out))
			refs = append(refs, gitRef{url: s.Source.URL, ref: "HEAD"})
		}
		out = append(out, st)
	}
	if len(refs) == 0 {
		return out
	}
	heads := lsRemoteAll(ctx, o.Remote, refs)
	for j, i := range pending {
		res := heads[refs[j]]
		if res.err != nil {
			out[i].Error = res.err.Error()
			continue
		}
		out[i].Latest = res.sha
		out[i].State = commitState(out[i].Current, res.sha)
		out[i].Error = commitReason(out[i].Current, res.sha)
	}
	return out
}

// claudeManifestPath is where a Claude-format marketplace keeps its catalog.
const claudeManifestPath = ".claude-plugin/marketplace.json"

// ClaudeFormatInput is what CheckClaudeFormat checks.
type ClaudeFormatInput struct {
	Tool         domain.ToolID
	Marketplaces []domain.Marketplace
	Plugins      []domain.Plugin
	// LocalManifest returns a marketplace's local copy and its identity: the
	// commit sha of a clone, or the CatalogDigest of the catalog file. Only
	// the identity is used. It is called once per marketplace, concurrently.
	// nil means no local identity is known.
	LocalManifest func(mkt string) (MarketplaceManifest, string, error)
	// InstallPath returns the directory holding a plugin's installed copy,
	// by plugin ID; "" (or a nil func) means it is not known.
	InstallPath func(pluginID string) string
}

// remoteManifest is the upstream state of one marketplace.
type remoteManifest struct {
	manifest MarketplaceManifest
	sha      string // commit sha, or the content hash for url and local sources
	hash     string // CatalogDigest of the manifest
	repo     string // the git repository read at commit sha; "" for url and local sources
	root     string // a local marketplace's root, which its relative entries resolve from; "" for others
	err      error
}

// CheckClaudeFormat checks Claude-format marketplaces and plugins (Claude
// Code, OMP) against their upstream manifests, fetched once per marketplace
// with bounded parallelism: github and git sources through
// Remote.FetchFile, url sources through Remote.HTTPGet, local ones from
// disk.
//
// A marketplace is available when its local identity differs from the
// upstream one: the commit sha, or the manifest hash when the local identity
// is a file hash.
//
// A plugin kept in its marketplace's git repository (an entry whose source is
// a relative path) is compared with the version Claude Code computes for it
// there: its plugin.json version, else the entry's. The plugin.json files of a
// marketplace's plugins are read in one Remote.FetchFiles call, at the commit
// its manifest was read from, through symlinks that stay in the repository.
// When neither declares a version, Claude Code has none to compare either, so
// the plugin is compared by its files instead: its installed copy
// (InstallPath) against its directory upstream, listed with one
// Remote.ListTree call per marketplace. The same files make it StateUpToDate;
// any difference leaves it StateUnknown, naming the files, unless its version
// is derived from its commit and the marketplace moved on: an update then
// replaces it, so it is StateAvailable (see settleByFiles).
//
// A plugin kept in a local marketplace (a directory, or a manifest file whose
// plugins resolve from two levels up) is compared the same way there, from
// disk (see claudeLocalStatus). Claude Code's update copies such a plugin
// again even when it declares no version, so files that differ make it
// StateAvailable. A url marketplace has no repository or folder to read, so
// its relative entries stay StateUnknown.
//
// Any other plugin is compared the way Claude Code computes its version: from
// its own plugin.json, then its marketplace entry's version, then its commit.
// Its Version is compared with the entry's version (compareVersions) first
// only when the entry gives no git source (github, git, git-subdir or url),
// lists no version, or the plugin declares none itself (see declaredVersion),
// since then plugin.json cannot outrank the entry. Otherwise, or when that
// comparison is StateUnknown, the installed commit is compared with the
// upstream one (the pinned "sha", else LsRemote of the ref). A plugin that
// declares a version is then decided by version (see settleByCommit): when
// the commit moved, or no commit is recorded, by the version its plugin.json
// declares upstream, else the entry's, so a new commit that keeps the version
// is no update. Its plugin.json is read through symlinks that stay in the
// plugin's own directory. A repository that does not answer leaves it
// StateUnknown.
//
// Anything that cannot be decided is StateUnknown, with Error saying why: a
// source that failed, or what was missing to compare; the check itself never
// fails. Items keep the input order, marketplaces first.
func CheckClaudeFormat(ctx context.Context, o Options, in ClaudeFormatInput) []domain.UpdateStatus {
	n := len(in.Marketplaces)
	remotes := make([]remoteManifest, n)
	locals := make([]string, n)
	localErrs := make([]error, n)
	var g errgroup.Group
	g.SetLimit(updateParallelism)
	for i, m := range in.Marketplaces {
		g.Go(func() error {
			remotes[i] = fetchClaudeManifest(ctx, o, m.Source)
			if in.LocalManifest != nil {
				_, locals[i], localErrs[i] = in.LocalManifest(m.Name)
			}
			return nil
		})
	}
	_ = g.Wait()

	out := make([]domain.UpdateStatus, 0, n+len(in.Plugins))
	byName := make(map[string]int, n)
	for i, m := range in.Marketplaces {
		if _, dup := byName[m.Name]; !dup {
			byName[m.Name] = i
		}
		out = append(out, marketplaceStatus(in.Tool, m.Name, locals[i], localErrs[i], remotes[i]))
	}

	var (
		waits []upstreamWait
		reads []inRepoWait
	)
	for _, p := range in.Plugins {
		var install string
		if in.InstallPath != nil {
			install = in.InstallPath(p.ID)
		}
		st, w, rw := pluginStatus(in.Tool, p, install, byName, remotes)
		switch {
		case (w != nil || rw != nil) && o.Remote == nil:
			st.State, st.Error = domain.StateUnknown, errNoRemote.Error()
		case w != nil:
			w.out = len(out)
			waits = append(waits, *w)
		case rw != nil:
			rw.out = len(out)
			reads = append(reads, *rw)
		}
		out = append(out, st)
	}
	resolveUpstream(ctx, o.Remote, out, waits)
	readInRepo(ctx, o.Remote, out, remotes, reads)
	return out
}

// inRepoWait is a plugin kept in its marketplace's git repository, whose
// state waits on its plugin.json there.
type inRepoWait struct {
	out     int    // index of the plugin's status in the result
	mkt     int    // index of the marketplace in the remote manifests
	path    string // the plugin's plugin.json in the repository
	dir     string // the plugin's directory in the repository
	entry   string // the version the marketplace entry lists
	install string // the directory of its installed copy; "" when not known
	commit  string // the installed commit, when the installed version is derived from it (see declaredVersion); else ""
}

// readInRepo settles the plugins kept in their marketplace's repository by
// their plugin.json there, read with one FetchFiles call per marketplace at
// the commit its manifest was read from.
func readInRepo(ctx context.Context, r Remote, out []domain.UpdateStatus, remotes []remoteManifest, reads []inRepoWait) {
	paths := map[int][]string{}
	for _, w := range reads {
		paths[w.mkt] = append(paths[w.mkt], w.path)
	}
	res := resolveAll(groupKeys(paths), func(i int) filesResult {
		files, _, err := r.FetchFiles(ctx, remotes[i].repo, remotes[i].sha, paths[i])
		return filesResult{files: files, err: err}
	})
	var versionless []inRepoWait
	for _, w := range reads {
		if settleInRepo(&out[w.out], w, res[w.mkt]) && w.install != "" {
			versionless = append(versionless, w)
		}
	}
	compareInstalled(ctx, r, out, remotes, versionless)
}

// groupKeys sorts and de-duplicates each marketplace's list in byMkt and
// returns the marketplaces.
func groupKeys(byMkt map[int][]string) []int {
	mkts := make([]int, 0, len(byMkt))
	for i, l := range byMkt {
		slices.Sort(l)
		byMkt[i] = slices.Compact(l)
		mkts = append(mkts, i)
	}
	slices.Sort(mkts)
	return mkts
}

// filesResult is the outcome of one FetchFiles.
type filesResult struct {
	files map[string][]byte
	err   error
}

// settleInRepo compares a plugin kept in its marketplace's repository with
// the version Claude Code computes for it there: its plugin.json version
// first, then the marketplace entry's. Placeholders declare nothing. It
// reports whether neither declares a version.
func settleInRepo(st *domain.UpdateStatus, w inRepoWait, res filesResult) (versionless bool) {
	if res.err != nil {
		st.Error = "read plugin.json in the marketplace repository: " + res.err.Error()
		return false
	}
	var declared string
	if data, ok := res.files[w.path]; ok {
		v, err := manifestVersion(fileResult{data: data})
		if err != nil {
			st.Error = fmt.Sprintf("read %s in the marketplace repository: %v", w.path, err)
			return false
		}
		declared = v
	}
	latest := firstVersion(declared, w.entry)
	if latest == "" {
		st.Error = "neither plugin.json nor the marketplace entry declares a version"
		return true
	}
	st.Latest = latest
	st.State = compareVersions(st.Current, latest)
	if st.State == domain.StateUnknown {
		st.Error = versionReason(st.Current, latest)
	}
	return false
}

// The most an installed copy may hold to be compared file by file.
const (
	installedMaxFiles = 2000
	installedMaxBytes = 64 << 20
)

// compareInstalled settles plugins kept in their marketplace's repository
// that declare no version, by their files: an installed copy holding the
// same files as the plugin's directory upstream is up to date. JSON files
// whose bytes differ are compared by their data, as Claude Code rewrites
// some when it installs them. It lists the directories with one ListTree,
// and reads such JSON files with one FetchFiles, per marketplace.
func compareInstalled(ctx context.Context, r Remote, out []domain.UpdateStatus, remotes []remoteManifest, waits []inRepoWait) {
	dirs := map[int][]string{}
	for _, w := range waits {
		dirs[w.mkt] = append(dirs[w.mkt], w.dir)
	}
	trees := resolveAll(groupKeys(dirs), func(i int) treeResult {
		files, err := r.ListTree(ctx, remotes[i].repo, remotes[i].sha, dirs[i])
		return treeResult{files: files, err: err}
	})
	diffs := make([]fileDiff, len(waits))
	jsonPaths := map[int][]string{}
	for k, w := range waits {
		d := &diffs[k]
		if err := trees[w.mkt].err; err != nil {
			d.err = "list the plugin's files in the marketplace repository: " + err.Error()
			continue
		}
		local, err := pluginFiles(w.install, installedMaxFiles, installedMaxBytes)
		if err != nil {
			d.err = "read the installed copy: " + err.Error()
			continue
		}
		d.differ, d.json = diffFiles(filesUnder(trees[w.mkt].files, w.dir), local)
		for _, p := range d.json {
			jsonPaths[w.mkt] = append(jsonPaths[w.mkt], repoPath(w.dir, p))
		}
	}
	jsons := resolveAll(groupKeys(jsonPaths), func(i int) filesResult {
		files, _, err := r.FetchFiles(ctx, remotes[i].repo, remotes[i].sha, jsonPaths[i])
		return filesResult{files: files, err: err}
	})
	for k, w := range waits {
		settleByFiles(&out[w.out], w, diffs[k], jsons[w.mkt], remotes[w.mkt].sha)
	}
}

// treeResult is the outcome of one ListTree.
type treeResult struct {
	files map[string]string
	err   error
}

// fileDiff is how an installed copy differs from its plugin's directory
// upstream, by paths relative to both.
type fileDiff struct {
	err    string   // why the two could not be compared
	differ []string // files that differ
	json   []string // JSON files on both sides whose bytes differ
}

// diffFiles compares a plugin's files upstream with its installed copy's,
// both by relative path with their git object ids. A JSON file on both
// sides whose bytes differ goes to json, to be compared by its data; any
// other difference, a file that is not a regular one upstream included, to
// differ. Both are sorted.
func diffFiles(upstream, local map[string]string) (differ, json []string) {
	for p, id := range upstream {
		lid, ok := local[p]
		switch {
		case ok && lid == id:
		case ok && id != "" && path.Ext(p) == ".json":
			json = append(json, p)
		default:
			differ = append(differ, p)
		}
	}
	for p := range local {
		if _, ok := upstream[p]; !ok {
			differ = append(differ, p)
		}
	}
	slices.Sort(differ)
	slices.Sort(json)
	return differ, json
}

// settleByFiles decides a plugin from how its installed copy differs from
// upstream at commit upstream: up to date when nothing does, once the JSON
// files whose bytes differ are compared by their data. A copy that differs
// is StateUnknown, unless its version is derived from its commit and the
// marketplace moved on: Claude Code then derives a new version from the new
// commit, and its update replaces the copy, so it is StateAvailable.
func settleByFiles(st *domain.UpdateStatus, w inRepoWait, d fileDiff, jsons filesResult, upstream string) {
	if d.err != "" {
		st.Error = d.err
		return
	}
	differ := d.differ
	if len(d.json) > 0 {
		if jsons.err != nil {
			st.Error = "read the plugin's JSON files in the marketplace repository: " + jsons.err.Error()
			return
		}
		for _, p := range d.json {
			up, ok := jsons.files[repoPath(w.dir, p)]
			local, err := os.ReadFile(filepath.Join(w.install, filepath.FromSlash(p))) //nolint:gosec // G304: a file of the plugin's installed copy
			if !ok || err != nil || CatalogDigest(up) != CatalogDigest(local) {
				differ = append(differ, p)
			}
		}
		slices.Sort(differ)
	}
	if len(differ) > 0 {
		if w.commit != "" && !sameCommit(w.commit, upstream) {
			st.State, st.Latest = domain.StateAvailable, upstream[:min(len(upstream), commitVersionLen)]
			st.Error = "installed copy differs from upstream: " + fileList(differ)
			return
		}
		st.Error = differReason(differ, st.Current)
		return
	}
	st.State, st.Latest, st.Error = domain.StateUpToDate, st.Current, ""
}

// differReason names the files an installed copy differs in, the first
// three of them. With no version recorded, an update has nothing to compare
// and keeps the copy, so it says to reinstall.
func differReason(paths []string, current string) string {
	reason := "installed copy differs from upstream: " + fileList(paths)
	if isPlaceholderVersion(current) {
		reason += "; with no version to compare, an update does not replace it: reinstall the plugin"
	}
	return reason
}

// fileList names the first three of paths, and how many more there are.
func fileList(paths []string) string {
	shown, more := paths, ""
	if len(paths) > 3 {
		shown, more = paths[:3], fmt.Sprintf(" and %d more", len(paths)-3)
	}
	return strings.Join(shown, ", ") + more
}

// filesUnder returns the files of tree under the repository directory dir
// ("." for all), by path relative to it.
func filesUnder(tree map[string]string, dir string) map[string]string {
	if dir == "." {
		return tree
	}
	out := map[string]string{}
	for p, id := range tree {
		if rel, ok := strings.CutPrefix(p, dir+"/"); ok {
			out[rel] = id
		}
	}
	return out
}

// repoPath is the repository path of the file p of the plugin at dir.
func repoPath(dir, p string) string {
	if dir == "." {
		return p
	}
	return dir + "/" + p
}

// relativeSource returns the path of a plugin entry whose source is a path
// string: a plugin kept in the marketplace's own repository.
func relativeSource(raw json.RawMessage) (string, bool) {
	var s *string // nil for a JSON null, which is no source
	if err := json.Unmarshal(raw, &s); err != nil || s == nil {
		return "", false
	}
	return *s, true
}

// inRepoManifestPath is where a plugin kept in its marketplace's repository
// has its plugin.json there, under the directory inRepoDir resolves.
func inRepoManifestPath(pluginRoot, source string) (string, error) {
	dir, err := inRepoDir(pluginRoot, source)
	if err != nil {
		return "", err
	}
	return path.Join(dir, pluginManifestPath), nil
}

// inRepoDir is the directory of a plugin kept in its marketplace, relative
// to the marketplace root, slash-separated. Its source resolves from the root
// as Claude Code documents it: a path starting with "./" (or ".") from the
// root, a bare name under the marketplace's pluginRoot. A path with "..", or
// one git could not read, is an error saying so.
func inRepoDir(pluginRoot, source string) (string, error) {
	shown := fmt.Sprintf("%q", source)
	var dir string
	switch {
	case source == "." || strings.HasPrefix(source, "./"):
		dir = source
	case pluginRoot != "" && source != "":
		shown = fmt.Sprintf("%q under pluginRoot %q", source, pluginRoot)
		dir = pluginRoot + "/" + source
	default:
		return "", fmt.Errorf(`marketplace entry path %s does not start with "./"`, shown)
	}
	if slices.Contains(strings.Split(dir, "/"), "..") {
		return "", fmt.Errorf(`marketplace entry path %s contains ".."`, shown)
	}
	if path.IsAbs(dir) {
		return "", fmt.Errorf("marketplace entry path %s is not relative", shown)
	}
	dir = path.Clean(dir)
	if strings.HasPrefix(dir, "-") || strings.ContainsAny(dir, "\x00\r\n") {
		return "", fmt.Errorf("marketplace entry path %s is not a usable path", shown)
	}
	return dir, nil
}

// pluginManifestPath is where a plugin keeps its manifest, under its root.
const pluginManifestPath = ".claude-plugin/plugin.json"

// upstreamWait is a plugin whose state waits on its upstream repository.
type upstreamWait struct {
	out     int    // index of the plugin's status in the result
	url     string // the repository
	ref     string // its ref to follow, "" for HEAD
	sha     string // the commit the marketplace pins, "" to follow ref
	path    string // the plugin's root in the repository, "" for its root
	commit  string // the installed commit, "" when none is recorded
	version string // the installed version the plugin declares, see declaredVersion
	entry   string // the version its marketplace entry lists, "" for none
}

// manifestRef is the plugin's upstream plugin.json: at the pinned commit,
// else at the ref, where Claude Code reads it too. Claude Code installs only
// the plugin's own directory, without the symlinks that leave it, so
// plugin.json is not read through one.
func (w upstreamWait) manifestRef() fileRef {
	return fileRef{url: w.url, ref: cmp.Or(w.sha, w.ref), root: path.Clean(w.path), path: path.Join(w.path, pluginManifestPath)}
}

// resolveUpstream settles the plugins waiting on their upstream (see
// CheckClaudeFormat): first the commits, with one LsRemote per distinct ref,
// then the plugin.json of each plugin that declares a version and whose
// commit moved or is not recorded.
func resolveUpstream(ctx context.Context, r Remote, out []domain.UpdateStatus, waits []upstreamWait) {
	var refs []gitRef
	for _, w := range waits {
		if w.commit != "" && w.sha == "" {
			refs = append(refs, gitRef{url: w.url, ref: w.ref})
		}
	}
	heads := lsRemoteAll(ctx, r, refs)
	var reads []upstreamWait
	for _, w := range waits {
		if w.commit != "" && w.sha == "" {
			st := &out[w.out]
			res := heads[gitRef{url: w.url, ref: w.ref}]
			if res.err != nil {
				st.Error = res.err.Error()
				continue
			}
			st.Latest = res.sha
			st.State = commitState(w.commit, res.sha)
			st.Error = commitReason(w.commit, res.sha)
			if !settleByCommit(st, w) {
				continue
			}
		}
		reads = append(reads, w)
	}
	files := make([]fileRef, len(reads))
	for i, w := range reads {
		files[i] = w.manifestRef()
	}
	manifests := fetchFileAll(ctx, r, files)
	for _, w := range reads {
		settleByManifest(&out[w.out], w, manifests[w.manifestRef()])
	}
}

// settleByCommit finishes a plugin whose installed commit was compared with
// the upstream one, and reports whether its upstream plugin.json must still
// be read. A plugin that declares no version (see declaredVersion) is decided
// by its commit. One that does is decided by the version Claude Code would
// compute upstream: after a new commit, plugin.json is needed. At the same
// commit plugin.json is the installed one, so it is needed only when the
// entry's version is not the installed one, to tell which of the two Claude
// Code takes.
func settleByCommit(st *domain.UpdateStatus, w upstreamWait) bool {
	if w.version == "" {
		return false
	}
	switch st.State {
	case domain.StateAvailable:
		return true
	case domain.StateUpToDate:
		if w.entry == "" {
			return false
		}
		if compareVersions(w.version, w.entry) != domain.StateUpToDate {
			return true
		}
		st.Current, st.Latest = w.version, w.entry
	}
	return false
}

// settleByManifest decides a plugin by the version its upstream plugin.json
// declares. When it declares none Claude Code falls back to the entry's
// version, then to the commit, so the commit comparison already made stands.
func settleByManifest(st *domain.UpdateStatus, w upstreamWait, res fileResult) {
	latest, err := manifestVersion(res)
	switch {
	case err != nil:
		st.State, st.Error = domain.StateUnknown, "read upstream plugin.json: "+err.Error()
	case !isPlaceholderVersion(latest):
		settleVersions(st, w.version, latest)
	case w.entry != "":
		settleVersions(st, w.version, w.entry)
	case w.commit == "":
		st.Error = "the upstream plugin.json declares no version, and no installed commit is recorded"
	}
}

// settleVersions decides a plugin by its installed version and the latest.
func settleVersions(st *domain.UpdateStatus, current, latest string) {
	st.Current, st.Latest = current, latest
	st.State = compareVersions(current, latest)
	st.Error = ""
	if st.State == domain.StateUnknown {
		st.Error = versionReason(current, latest)
	}
}

// manifestVersion is the version a fetched plugin.json declares. A file
// missing at a commit that exists declares none; a commit or ref that cannot
// be found is an error.
func manifestVersion(res fileResult) (string, error) {
	if errors.Is(res.err, domain.ErrNotFound) && res.sha != "" {
		return "", nil
	}
	if res.err != nil {
		return "", res.err
	}
	var m struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(res.data, &m); err != nil {
		return "", err
	}
	return strings.TrimSpace(m.Version), nil
}

// commitVersionLen is how many hex digits of a commit Claude Code takes as a
// plugin's version when nothing declares one.
const commitVersionLen = 12

// declaredVersion returns the version a plugin declares, trimmed: "" for a
// placeholder, and for the version Claude Code derives from the installed
// commit when the plugin declares none (the commit's first 12 hex digits,
// followed by "-<suffix>" for git-subdir sources).
func declaredVersion(p domain.Plugin) string {
	v := strings.TrimSpace(p.Version)
	head, _, _ := strings.Cut(v, "-")
	if isPlaceholderVersion(v) || (isHex(head) && sameCommit(head, p.CommitSHA)) {
		return ""
	}
	return v
}

// firstVersion returns the first of vs, trimmed, that is not a placeholder;
// "" when each is one.
func firstVersion(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); !isPlaceholderVersion(v) {
			return v
		}
	}
	return ""
}

// isHex reports whether s is a non-empty run of hex digits.
func isHex(s string) bool {
	return s != "" && strings.Trim(s, "0123456789abcdefABCDEF") == ""
}

// fetchClaudeManifest reads a marketplace's upstream manifest.
func fetchClaudeManifest(ctx context.Context, o Options, src domain.MarketplaceSource) remoteManifest {
	var (
		data            []byte
		sha, repo, root string
		err             error
	)
	switch src.Type {
	case domain.SourceGitHub, domain.SourceGit:
		if o.Remote == nil {
			return remoteManifest{err: errNoRemote}
		}
		repo = gitURL(src)
		data, sha, err = o.Remote.FetchFile(ctx, repo, src.Ref, ".", claudeManifestPath)
	case domain.SourceURL:
		if o.Remote == nil {
			return remoteManifest{err: errNoRemote}
		}
		data, err = o.Remote.HTTPGet(ctx, src.Value)
	case domain.SourceLocal:
		if !filepath.IsAbs(src.Value) {
			return remoteManifest{err: fmt.Errorf("local marketplace path %q is not absolute", src.Value)}
		}
		data, root, err = readLocalManifest(src.Value)
	default:
		return remoteManifest{err: fmt.Errorf("unsupported marketplace source %q", src.Type)}
	}
	if err != nil {
		return remoteManifest{err: fmt.Errorf("fetch marketplace manifest: %w", err)}
	}
	m, err := ParseMarketplaceManifest(data)
	if err != nil {
		return remoteManifest{err: err}
	}
	hash := CatalogDigest(data)
	if sha == "" {
		sha, repo = hash, ""
	}
	return remoteManifest{manifest: m, sha: sha, hash: hash, repo: repo, root: root}
}

// readLocalManifest reads a local marketplace: a directory holding
// .claude-plugin/marketplace.json, or the manifest file itself. It returns
// the marketplace's root as Claude Code resolves it: the directory, or two
// levels up from the file, where .claude-plugin/marketplace.json sits.
func readLocalManifest(p string) (data []byte, root string, err error) {
	root = filepath.Dir(filepath.Dir(p))
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		root, p = p, filepath.Join(p, claudeManifestPath)
	}
	data, err = os.ReadFile(p) //nolint:gosec // G304: the marketplace's own configured path
	return data, root, err
}

func marketplaceStatus(tool domain.ToolID, name, local string, localErr error, r remoteManifest) domain.UpdateStatus {
	st := domain.UpdateStatus{
		Tool: tool, Kind: domain.KindMarketplace, Ref: name, Current: local, State: domain.StateUnknown,
	}
	switch {
	case r.err != nil:
		st.Error = r.err.Error()
		return st
	case localErr != nil:
		st.Latest, st.Error = r.sha, localErr.Error()
		return st
	}
	st.Latest = r.sha
	// A local file hash (OMP) is compared with the manifest hash, not with
	// the commit sha of a git source.
	if sameCommit(local, r.hash) || (len(local) == len(r.hash) && len(r.sha) != len(r.hash)) {
		st.Latest = r.hash
	}
	st.State = commitState(local, st.Latest)
	switch {
	case st.State != domain.StateUnknown:
	case local == "":
		st.Error = "no local revision to compare"
	default:
		st.Error = commitReason(local, st.Latest)
	}
	return st
}

// pluginStatus decides a plugin's state from its marketplace's upstream
// manifest, as far as it can without a remote call. A non-nil wait means the
// state hangs on the plugin's upstream repository (see resolveUpstream), with
// Current already set to the installed commit when one is recorded.
func pluginStatus(tool domain.ToolID, p domain.Plugin, install string, byName map[string]int, remotes []remoteManifest) (domain.UpdateStatus, *upstreamWait, *inRepoWait) {
	st := domain.UpdateStatus{Tool: tool, Kind: domain.KindPlugin, Ref: p.ID, Current: p.Version, State: domain.StateUnknown}
	name, mkt := p.Name, p.Marketplace
	if name == "" || mkt == "" {
		idName, idMkt := domain.SplitPluginID(p.ID)
		name, mkt = cmp.Or(name, idName), cmp.Or(mkt, idMkt)
	}
	i, ok := byName[mkt]
	if !ok {
		st.Error = fmt.Sprintf("marketplace %q is not registered", mkt)
		return st, nil, nil
	}
	r := remotes[i]
	if r.err != nil {
		st.Error = fmt.Sprintf("marketplace %q: %v", mkt, r.err)
		return st, nil, nil
	}
	idx := slices.IndexFunc(r.manifest.Plugins, func(e ManifestPlugin) bool { return e.Name == name })
	if idx < 0 {
		st.Error = fmt.Sprintf("not listed in marketplace %q", mkt)
		return st, nil, nil
	}
	entry := r.manifest.Plugins[idx]
	if rel, ok := relativeSource(entry.Source); ok && r.repo != "" {
		pj, err := inRepoManifestPath(r.manifest.PluginRoot, rel)
		if err != nil {
			st.Error = err.Error()
			return st, nil, nil
		}
		w := &inRepoWait{mkt: i, path: pj, dir: path.Dir(path.Dir(pj)), entry: entry.Version, install: install}
		if declaredVersion(p) == "" && !isPlaceholderVersion(strings.TrimSpace(p.Version)) {
			w.commit = p.CommitSHA
		}
		return st, nil, w
	}
	if _, ok := relativeSource(entry.Source); ok && r.root != "" {
		p.Name, p.Marketplace = name, mkt
		return claudeLocalStatus(tool, p, install, r), nil, nil
	}
	declared := declaredVersion(p)
	src, ok := pluginGitSource(entry.Source)
	entryVersion := firstVersion(entry.Version)
	// Claude Code takes the version from the plugin's own plugin.json before
	// the entry's, so the entry decides alone only for a plugin that has no
	// repository of its own, or declares no version itself.
	if !ok || declared == "" || entryVersion == "" {
		st.Latest = entry.Version
		st.State = compareVersions(p.Version, entry.Version)
		if st.State != domain.StateUnknown {
			return st, nil, nil
		}
	}
	if p.CommitSHA == "" && (declared == "" || !ok) {
		st.Error = versionReason(p.Version, entry.Version) + ", and no installed commit is recorded"
		return st, nil, nil
	}
	if !ok {
		st.Error = noUpstreamReason(entry.Source)
		return st, nil, nil
	}
	w := &upstreamWait{url: src.URL, ref: src.Ref, sha: src.SHA, commit: p.CommitSHA, version: declared, entry: entryVersion}
	if src.Source == "git-subdir" {
		w.path = src.Path
	}
	if p.CommitSHA == "" {
		return st, w, nil
	}
	st.Current, st.Latest = p.CommitSHA, ""
	if src.SHA == "" {
		return st, w, nil
	}
	st.Latest = src.SHA
	st.State = commitState(st.Current, st.Latest)
	if !settleByCommit(&st, *w) {
		return st, nil, nil
	}
	return st, w, nil
}

// noUpstreamReason explains a plugin entry whose source is not a git
// repository, so no upstream commit can be compared.
func noUpstreamReason(raw json.RawMessage) string {
	src, ok := parseClaudeSource(raw)
	switch {
	case !ok || src.Source == "":
		return "marketplace entry has no usable source; no upstream to compare"
	case src.Source == "local" || src.Source == "directory" || src.Source == "file":
		return "marketplace entry is a local path; no upstream to compare"
	case src.Source == "github" || src.Source == "git" || src.Source == "git-subdir" || src.Source == "url":
		return "marketplace entry names no repository; no upstream to compare"
	}
	return fmt.Sprintf("marketplace entry is a %q source; no upstream to compare", src.Source)
}

// pluginGitSource returns a plugin entry's source when it is a git
// repository, with URL resolved for github sources.
func pluginGitSource(raw json.RawMessage) (claudeSourceObject, bool) {
	src, ok := parseClaudeSource(raw)
	if !ok {
		return claudeSourceObject{}, false
	}
	switch src.Source {
	case "github":
		src.URL = gitURL(domain.MarketplaceSource{Type: domain.SourceGitHub, Value: src.Repo})
	case "git", "git-subdir", "url":
	default:
		return claudeSourceObject{}, false
	}
	return src, src.URL != ""
}

// gitURL returns the clone URL of a github or git source.
func gitURL(src domain.MarketplaceSource) string {
	if src.Type == domain.SourceGitHub {
		return "https://github.com/" + src.Value + ".git"
	}
	return src.Value
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// CatalogDigest identifies a marketplace catalog by its data: the sha256
// (hex) of its JSON re-encoded with sorted object keys and no insignificant
// whitespace, so a copy that a tool re-formatted when saving it still
// matches its source. Bytes that are not one JSON value are hashed as they
// are.
func CatalogDigest(b []byte) string {
	var v any
	if err := json.Unmarshal(b, &v); err == nil {
		if c, err := json.Marshal(v); err == nil {
			b = c
		}
	}
	return sha256Hex(b)
}
