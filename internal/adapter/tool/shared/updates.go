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
type fileRef struct{ url, ref, path string }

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
		data, sha, err := r.FetchFile(ctx, k.url, k.ref, k.path)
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
	// commit sha of a clone, or the sha256 (hex) of the catalog file. Only
	// the identity is used. It is called once per marketplace, concurrently.
	// nil means no local identity is known.
	LocalManifest func(mkt string) (MarketplaceManifest, string, error)
}

// remoteManifest is the upstream state of one marketplace.
type remoteManifest struct {
	manifest MarketplaceManifest
	sha      string // commit sha, or the content hash for url and local sources
	hash     string // sha256 (hex) of the manifest bytes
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
// A plugin compares its Version with the version its marketplace entry lists
// (compareVersions). That version is taken as is, although Claude Code
// prefers the plugin.json version when both are set (its docs advise against
// setting both). When the comparison is StateUnknown and the entry gives a
// git source (github, git, git-subdir or url), the plugin is compared
// upstream the way Claude Code computes a version: from the plugin's own
// plugin.json, from the commit only when it declares none. The installed
// commit is compared with the upstream one (the pinned "sha", else LsRemote
// of the ref). When that moved, or no commit is recorded, a plugin that
// declares a version (see declaredVersion) is compared with the version its
// plugin.json declares upstream instead, so a new commit that keeps the
// version is no update.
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

	var waits []upstreamWait
	for _, p := range in.Plugins {
		st, w := pluginStatus(in.Tool, p, byName, remotes)
		if w != nil {
			if o.Remote == nil {
				st.State, st.Error = domain.StateUnknown, errNoRemote.Error()
			} else {
				w.out = len(out)
				waits = append(waits, *w)
			}
		}
		out = append(out, st)
	}
	resolveUpstream(ctx, o.Remote, out, waits)
	return out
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
}

// manifestRef is the plugin's upstream plugin.json: at the pinned commit,
// else at the ref, where Claude Code reads it too.
func (w upstreamWait) manifestRef() fileRef {
	return fileRef{url: w.url, ref: cmp.Or(w.sha, w.ref), path: path.Join(w.path, pluginManifestPath)}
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
			if st.State != domain.StateAvailable || w.version == "" {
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

// settleByManifest decides a plugin by the version its upstream plugin.json
// declares. When it declares none Claude Code falls back to the commit, so
// the commit comparison already made stands.
func settleByManifest(st *domain.UpdateStatus, w upstreamWait, res fileResult) {
	latest, err := manifestVersion(res)
	switch {
	case err != nil:
		st.State, st.Error = domain.StateUnknown, "read upstream plugin.json: "+err.Error()
	case isPlaceholderVersion(latest):
		if w.commit == "" {
			st.Error = "the upstream plugin.json declares no version, and no installed commit is recorded"
		}
	default:
		st.Current, st.Latest = w.version, latest
		st.State = compareVersions(w.version, latest)
		st.Error = ""
		if st.State == domain.StateUnknown {
			st.Error = versionReason(w.version, latest)
		}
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

// isHex reports whether s is a non-empty run of hex digits.
func isHex(s string) bool {
	return s != "" && strings.Trim(s, "0123456789abcdefABCDEF") == ""
}

// fetchClaudeManifest reads a marketplace's upstream manifest.
func fetchClaudeManifest(ctx context.Context, o Options, src domain.MarketplaceSource) remoteManifest {
	var (
		data []byte
		sha  string
		err  error
	)
	switch src.Type {
	case domain.SourceGitHub, domain.SourceGit:
		if o.Remote == nil {
			return remoteManifest{err: errNoRemote}
		}
		data, sha, err = o.Remote.FetchFile(ctx, gitURL(src), src.Ref, claudeManifestPath)
	case domain.SourceURL:
		if o.Remote == nil {
			return remoteManifest{err: errNoRemote}
		}
		data, err = o.Remote.HTTPGet(ctx, src.Value)
	case domain.SourceLocal:
		if !filepath.IsAbs(src.Value) {
			return remoteManifest{err: fmt.Errorf("local marketplace path %q is not absolute", src.Value)}
		}
		data, err = readLocalManifest(src.Value)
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
	hash := sha256Hex(data)
	if sha == "" {
		sha = hash
	}
	return remoteManifest{manifest: m, sha: sha, hash: hash}
}

// readLocalManifest reads a local marketplace: a directory holding
// .claude-plugin/marketplace.json, or the manifest file itself.
func readLocalManifest(p string) ([]byte, error) {
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		p = filepath.Join(p, claudeManifestPath)
	}
	return os.ReadFile(p) //nolint:gosec // G304: the marketplace's own configured path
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
func pluginStatus(tool domain.ToolID, p domain.Plugin, byName map[string]int, remotes []remoteManifest) (domain.UpdateStatus, *upstreamWait) {
	st := domain.UpdateStatus{Tool: tool, Kind: domain.KindPlugin, Ref: p.ID, Current: p.Version, State: domain.StateUnknown}
	name, mkt := p.Name, p.Marketplace
	if name == "" || mkt == "" {
		idName, idMkt := SplitPluginID(p.ID)
		name, mkt = cmp.Or(name, idName), cmp.Or(mkt, idMkt)
	}
	i, ok := byName[mkt]
	if !ok {
		st.Error = fmt.Sprintf("marketplace %q is not registered", mkt)
		return st, nil
	}
	r := remotes[i]
	if r.err != nil {
		st.Error = fmt.Sprintf("marketplace %q: %v", mkt, r.err)
		return st, nil
	}
	idx := slices.IndexFunc(r.manifest.Plugins, func(e ManifestPlugin) bool { return e.Name == name })
	if idx < 0 {
		st.Error = fmt.Sprintf("not listed in marketplace %q", mkt)
		return st, nil
	}
	entry := r.manifest.Plugins[idx]
	st.Latest = entry.Version
	st.State = compareVersions(p.Version, entry.Version)
	if st.State != domain.StateUnknown {
		return st, nil
	}
	declared := declaredVersion(p)
	src, ok := pluginGitSource(entry.Source)
	if p.CommitSHA == "" && (declared == "" || !ok) {
		st.Error = versionReason(p.Version, entry.Version) + ", and no installed commit is recorded"
		return st, nil
	}
	if !ok {
		st.Error = noUpstreamReason(entry.Source)
		return st, nil
	}
	w := &upstreamWait{url: src.URL, ref: src.Ref, sha: src.SHA, commit: p.CommitSHA, version: declared}
	if src.Source == "git-subdir" {
		w.path = src.Path
	}
	if p.CommitSHA == "" {
		return st, w
	}
	st.Current, st.Latest = p.CommitSHA, ""
	if src.SHA == "" {
		return st, w
	}
	st.Latest = src.SHA
	st.State = commitState(st.Current, st.Latest)
	if st.State != domain.StateAvailable || declared == "" {
		return st, nil
	}
	return st, w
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
