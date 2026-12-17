// Package remote answers "what is the latest version upstream?" for update
// checks: git refs and files, plain HTTP and npm's latest version. It never
// touches any tool's files.
package remote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

const (
	defaultTimeout = 15 * time.Second
	maxBody        = 5 << 20
	lockRetry      = 50 * time.Millisecond
)

var (
	scpLike  = regexp.MustCompile(`^[A-Za-z0-9._-]+@([A-Za-z0-9._-]+):[^:\s]\S*$`)
	hexSHA   = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	npmName  = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)
	dirLocks sync.Map // dir -> *sync.Mutex

	userinfo = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s]*@`)
)

const maxStderr = 300

// Client talks to git remotes, HTTP endpoints and the npm registry.
type Client struct {
	Runner      execx.Runner
	Git         string        // git binary, "git" when empty
	HTTP        *http.Client  // default client when nil
	NPMRegistry string        // "https://registry.npmjs.org" when empty
	CacheDir    string        // parent of per-repo fetch directories
	Timeout     time.Duration // per call; 15s when zero

	httpOnce sync.Once
	httpDef  *http.Client
}

// redactURL strips userinfo (user:password@) from every URL in s.
func redactURL(s string) string {
	return userinfo.ReplaceAllString(s, "$1")
}

// safeError carries a redacted message; the cause stays reachable through
// Unwrap for errors.Is without leaking into Error().
type safeError struct {
	msg   string
	cause error
}

func (e *safeError) Error() string { return e.msg }
func (e *safeError) Unwrap() error { return e.cause }

// gitError reports a failed git invocation with redacted, tail-limited stderr.
type gitError struct {
	code   int
	stderr string
}

func (e *gitError) Error() string {
	if e.stderr == "" {
		return fmt.Sprintf("git exited %d", e.code)
	}
	return fmt.Sprintf("git exited %d: %s", e.code, e.stderr)
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxStderr {
		s = "..." + s[len(s)-maxStderr:]
	}
	return s
}

// scrub removes credentials from text, including a raw echo of repoURL.
func scrub(text, repoURL string) string {
	if repoURL != "" {
		text = strings.ReplaceAll(text, repoURL, redactURL(repoURL))
	}
	return redactURL(text)
}

// GitHubURL returns the clone URL for an "owner/repo" shorthand.
func GitHubURL(ownerRepo string) string {
	return "https://github.com/" + ownerRepo + ".git"
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return defaultTimeout
}

func (c *Client) gitBin() string {
	if c.Git != "" {
		return c.Git
	}
	return "git"
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", domain.ErrInvalidArgument, fmt.Sprintf(format, a...))
}

func hasSpaceOrControl(s string) bool {
	for _, r := range s {
		if r <= ' ' || r == 0x7f {
			return true
		}
	}
	return false
}

// validateURL accepts only transports that cannot execute commands.
func validateURL(u string) error {
	if u == "" || strings.HasPrefix(u, "-") || hasSpaceOrControl(u) {
		return invalid("repository url %q", redactURL(u))
	}
	for _, p := range []string{"https://", "http://", "ssh://", "git://"} {
		if strings.HasPrefix(u, p) {
			parsed, err := url.Parse(u)
			if err != nil || parsed.Hostname() == "" || strings.HasPrefix(parsed.Hostname(), "-") {
				return invalid("repository url %q has no valid host", redactURL(u))
			}
			return nil
		}
	}
	if strings.HasPrefix(u, "file://") {
		return nil
	}
	if m := scpLike.FindStringSubmatch(u); m != nil && !strings.HasPrefix(m[1], "-") {
		return nil
	}
	return invalid("unsupported repository url %q", redactURL(u))
}

func validateRef(ref string) error {
	if strings.HasPrefix(ref, "-") || hasSpaceOrControl(ref) || strings.ContainsAny(ref, ":+*?[\\^~") || strings.Contains(ref, "..") {
		return invalid("ref %q", ref)
	}
	return nil
}

func validatePath(p string) error {
	if p == "" || strings.HasPrefix(p, "-") || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\x00\n\r") {
		return invalid("path %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return invalid("path %q", p)
		}
	}
	if c := path.Clean(p); c == "." || c != p {
		return invalid("path %q", p) // not canonical: git reports paths only in canonical form
	}
	return nil
}

func refOrHead(ref string) string {
	if ref == "" {
		return "HEAD"
	}
	return ref
}

func (c *Client) git(ctx context.Context, repoURL string, args ...string) (string, error) {
	return c.gitWith(ctx, repoURL, gitOpts{}, args...)
}

// gitOpts holds what a git run needs beyond its arguments.
type gitOpts struct {
	env   []string // added to the defaults
	stdin string
	// local runs git in a cache repository without the promisor remote, so
	// it reads the cache only and cannot download.
	local bool
}

func (c *Client) gitWith(ctx context.Context, repoURL string, o gitOpts, args ...string) (string, error) {
	if c.Runner == nil {
		return "", invalid("no command runner configured")
	}
	full := append([]string{"-c", "protocol.ext.allow=never"}, args...)
	res, err := c.Runner.Run(ctx, execx.Cmd{
		Path: c.gitBin(), Args: full, Env: append([]string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}, o.env...),
		Stdin: o.stdin, Timeout: c.timeout(),
	})
	if err != nil {
		var ee *execx.ExitError
		if errors.As(err, &ee) {
			return res.Stdout, &gitError{code: ee.ExitCode, stderr: tail(scrub(ee.Stderr, repoURL))}
		}
		return res.Stdout, &safeError{msg: scrub(err.Error(), repoURL), cause: err}
	}
	return res.Stdout, nil
}

// LsRemote returns the commit sha that ref (HEAD when empty) points to.
func (c *Client) LsRemote(ctx context.Context, repoURL, ref string) (string, error) {
	if err := validateURL(repoURL); err != nil {
		return "", err
	}
	if err := validateRef(ref); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	out, err := c.git(ctx, repoURL, "ls-remote", repoURL, refOrHead(ref))
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s: %w", redactURL(repoURL), err)
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return "", fmt.Errorf("%w: ref %q not found in %s", domain.ErrNotFound, refOrHead(ref), redactURL(repoURL))
	}
	if !hexSHA.MatchString(fields[0]) {
		return "", fmt.Errorf("git ls-remote %s: unexpected output %q", redactURL(repoURL), tail(fields[0]))
	}
	return fields[0], nil
}

func notFoundStderr(err error) bool {
	var ge *gitError
	if !errors.As(err, &ge) {
		return false
	}
	s := ge.stderr
	return strings.Contains(s, "Not a valid object name") || strings.Contains(s, "bad file") ||
		strings.Contains(s, "does not exist in") || strings.Contains(s, "exists on disk, but not in") ||
		strings.Contains(s, "couldn't find remote ref")
}

// FetchFile shallow-fetches ref (HEAD when empty) into the cache and returns
// the content of path at that commit together with the commit sha. The fetch
// is blobless: it brings the commit and its trees, and git downloads the one
// file read on demand, so a large repository costs little more than a small
// one. A server without filter support sends the whole commit instead. A ref
// that is a full commit sha already in the cache is not fetched again.
//
// A path missing at that commit gives an error wrapping domain.ErrNotFound
// with the sha still returned; a missing ref gives domain.ErrNotFound and no
// sha. The timeout bounds the git work, not the wait for another call on the
// same repository.
func (c *Client) FetchFile(ctx context.Context, repoURL, ref, p string) ([]byte, string, error) {
	if err := validateURL(repoURL); err != nil {
		return nil, "", err
	}
	if err := validateRef(ref); err != nil {
		return nil, "", err
	}
	if err := validatePath(p); err != nil {
		return nil, "", err
	}
	var (
		content []byte
		sha     string
	)
	err := c.inCache(ctx, repoURL, func(ctx context.Context, dir string) error {
		commit, err := c.fetchCommit(ctx, repoURL, dir, ref)
		if err != nil {
			return err
		}
		out, err := c.cacheGit(ctx, repoURL, dir, "cat-file", "blob", commit+":"+p)
		if err != nil {
			if notFoundStderr(err) {
				sha = commit
				return fmt.Errorf("%w: %s in %s", domain.ErrNotFound, p, redactURL(repoURL))
			}
			return fmt.Errorf("git cat-file %s: %w", p, err)
		}
		content, sha = []byte(out), commit
		return nil
	})
	if err != nil {
		return nil, sha, err
	}
	return content, sha, nil
}

// FetchFiles is FetchFile for several files of one commit: it fetches the
// commit once, downloads the content of the files not yet in the cache in one
// request, and returns the files by path with the commit sha. A path missing
// at that commit, or not a regular file there, is left out. A missing ref
// gives domain.ErrNotFound and no sha.
func (c *Client) FetchFiles(ctx context.Context, repoURL, ref string, paths []string) (map[string][]byte, string, error) {
	if err := validateURL(repoURL); err != nil {
		return nil, "", err
	}
	if err := validateRef(ref); err != nil {
		return nil, "", err
	}
	for _, p := range paths {
		if err := validatePath(p); err != nil {
			return nil, "", err
		}
	}
	files := make(map[string][]byte, len(paths))
	var sha string
	err := c.inCache(ctx, repoURL, func(ctx context.Context, dir string) error {
		commit, err := c.fetchCommit(ctx, repoURL, dir, ref)
		if err != nil {
			return err
		}
		blobs, err := c.listFiles(ctx, repoURL, dir, commit, paths)
		if err != nil {
			return err
		}
		if err := c.downloadBlobs(ctx, repoURL, dir, blobs); err != nil {
			return err
		}
		for p, oid := range blobs {
			out, err := c.cacheGit(ctx, repoURL, dir, "cat-file", "blob", oid)
			if err != nil {
				return fmt.Errorf("git cat-file %s: %w", p, err)
			}
			files[p] = []byte(out)
		}
		sha = commit
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return files, sha, nil
}

// ListTree lists the files under dirs at a commit of repoURL, by repository
// path, with their git object ids, and downloads no file content. ref is
// fetched as FetchFiles fetches it: a full commit sha already in the cache is
// not fetched again. An entry that is not a regular file (a symlink, a
// submodule) is listed with an empty id. "." stands for the whole tree, and
// a directory missing at that commit lists nothing.
func (c *Client) ListTree(ctx context.Context, repoURL, ref string, dirs []string) (map[string]string, error) {
	if err := validateURL(repoURL); err != nil {
		return nil, err
	}
	if err := validateRef(ref); err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if d == "." { // the whole tree
			continue
		}
		if err := validatePath(d); err != nil {
			return nil, err
		}
	}
	files := map[string]string{}
	if len(dirs) == 0 {
		return files, nil
	}
	err := c.inCache(ctx, repoURL, func(ctx context.Context, dir string) error {
		commit, err := c.fetchCommit(ctx, repoURL, dir, ref)
		if err != nil {
			return err
		}
		out, err := c.cacheGit(ctx, repoURL, dir, append([]string{"--literal-pathspecs", "ls-tree", "-r", "-z", commit, "--"}, dirs...)...)
		if err != nil {
			return fmt.Errorf("git ls-tree: %w", err)
		}
		for _, entry := range strings.Split(out, "\x00") {
			meta, p, ok := strings.Cut(entry, "\t")
			f := strings.Fields(meta) // mode, type, id; modes 100644 and 100755 are regular files
			if !ok || len(f) != 3 {
				continue
			}
			files[p] = ""
			if (f[0] == "100644" || f[0] == "100755") && hexSHA.MatchString(f[2]) {
				files[p] = f[2]
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// inCache runs f in the cache repository of repoURL, created when missing,
// with that repository locked: one call at a time per repository, in this
// process and across processes. The timeout starts once the lock is held, so
// it bounds the git work, not the wait.
func (c *Client) inCache(ctx context.Context, repoURL string, f func(ctx context.Context, dir string) error) error {
	if c.CacheDir == "" {
		return invalid("no cache directory configured")
	}
	sum := sha256.Sum256([]byte(repoURL))
	base, err := filepath.Abs(c.CacheDir)
	if err != nil {
		return err
	}
	dir := filepath.Join(base, hex.EncodeToString(sum[:])[:16])
	if err := os.MkdirAll(base, 0o750); err != nil {
		return err
	}

	mu, _ := dirLocks.LoadOrStore(dir, &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	defer m.Unlock()
	fl := flock.New(dir + ".lock")
	if ok, err := fl.TryLockContext(ctx, lockRetry); err != nil || !ok {
		if err == nil {
			err = errors.New("lock not acquired")
		}
		return fmt.Errorf("lock %s: %w", dir, err)
	}
	defer func() { _ = fl.Unlock() }()
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()

	if !exists(filepath.Join(dir, ".git")) && !exists(filepath.Join(dir, "HEAD")) {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		if _, err := c.cacheGit(ctx, repoURL, dir, "init", "--quiet"); err != nil {
			return fmt.Errorf("git init: %w", err)
		}
	}
	if err := clearStaleLocks(dir); err != nil {
		return err
	}
	return f(ctx, dir)
}

// fetchCommit makes the commit of ref (HEAD when empty) available, blobless,
// in the cache repository dir and returns its sha. A full commit sha already
// there is not fetched again: a commit never changes.
func (c *Client) fetchCommit(ctx context.Context, repoURL, dir, ref string) (string, error) {
	if hexSHA.MatchString(ref) && c.hasCommit(ctx, repoURL, dir, ref) {
		return ref, nil
	}
	if _, err := c.cacheGit(ctx, repoURL, dir, "fetch", "--quiet", "--depth", "1", "--no-tags",
		"--filter=blob:none", promisorRemote, refOrHead(ref)); err != nil {
		if notFoundStderr(err) {
			return "", fmt.Errorf("%w: ref %q in %s", domain.ErrNotFound, refOrHead(ref), redactURL(repoURL))
		}
		return "", fmt.Errorf("git fetch %s: %w", redactURL(repoURL), err)
	}
	out, err := c.cacheGit(ctx, repoURL, dir, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %w", err)
	}
	sha := strings.TrimSpace(out)
	if !hexSHA.MatchString(sha) {
		return "", fmt.Errorf("git rev-parse: unexpected output %q", sha)
	}
	return sha, nil
}

// noLazyFetch keeps git from downloading a missing object while it looks it
// up (git 2.44 and later; earlier versions ignore it).
const noLazyFetch = "GIT_NO_LAZY_FETCH=1"

// hasCommit reports whether commit sha is in the cache repository dir. A
// missing commit is reported, never downloaded with all its history.
func (c *Client) hasCommit(ctx context.Context, repoURL, dir, sha string) bool {
	_, err := c.cacheGitWith(ctx, repoURL, dir, gitOpts{env: []string{noLazyFetch}, local: true},
		"cat-file", "-e", sha+"^{commit}")
	return err == nil
}

// listFiles maps each of paths that is a regular file at commit to its blob
// id. It reads trees only, and takes paths literally, never as patterns.
func (c *Client) listFiles(ctx context.Context, repoURL, dir, commit string, paths []string) (map[string]string, error) {
	blobs := make(map[string]string, len(paths))
	if len(paths) == 0 {
		return blobs, nil
	}
	want := make(map[string]bool, len(paths))
	for _, p := range paths {
		want[p] = true
	}
	out, err := c.cacheGit(ctx, repoURL, dir, append([]string{"--literal-pathspecs", "ls-tree", "-z", commit, "--"}, paths...)...)
	if err != nil {
		return nil, fmt.Errorf("git ls-tree: %w", err)
	}
	for _, entry := range strings.Split(out, "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		f := strings.Fields(meta) // mode, type, id; modes 100644 and 100755 are regular files
		if !ok || !want[p] || len(f) != 3 || (f[0] != "100644" && f[0] != "100755") || !hexSHA.MatchString(f[2]) {
			continue
		}
		blobs[p] = f[2]
	}
	return blobs, nil
}

// downloadBlobs downloads, in one request, the blobs not yet in the cache
// repository dir. The check for them asks git not to download each one it
// finds missing; git before 2.44 does so anyway, which is slower but leaves
// nothing to download here.
func (c *Client) downloadBlobs(ctx context.Context, repoURL, dir string, blobs map[string]string) error {
	if len(blobs) == 0 {
		return nil
	}
	var in strings.Builder
	for _, oid := range blobs {
		in.WriteString(oid + "\n")
	}
	out, err := c.cacheGitWith(ctx, repoURL, dir, gitOpts{env: []string{noLazyFetch}, stdin: in.String()},
		"cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	var missing []string
	for line := range strings.Lines(out) {
		if oid, ok := strings.CutSuffix(strings.TrimSpace(line), " missing"); ok && hexSHA.MatchString(oid) {
			missing = append(missing, oid)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	args := append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--filter=blob:none", promisorRemote},
		slices.Compact(missing)...)
	if _, err := c.cacheGit(ctx, repoURL, dir, args...); err != nil {
		return fmt.Errorf("git fetch %s: %w", redactURL(repoURL), err)
	}
	return nil
}

// cacheGit runs git in the cache repository dir of repoURL, with
// promisorRemote defined (promisorArgs) and automatic maintenance kept in the
// foreground: a detached gc could outlive the call, still holding a lock
// that the next call removes as stale (clearStaleLocks). Git passes -c
// settings on to the git processes it starts.
func (c *Client) cacheGit(ctx context.Context, repoURL, dir string, args ...string) (string, error) {
	return c.cacheGitWith(ctx, repoURL, dir, gitOpts{}, args...)
}

func (c *Client) cacheGitWith(ctx context.Context, repoURL, dir string, o gitOpts, args ...string) (string, error) {
	var full []string
	if !o.local {
		full = promisorArgs(repoURL)
	}
	full = append(full, "-c", "gc.autoDetach=false", "-c", "maintenance.autoDetach=false", "-C", dir)
	return c.gitWith(ctx, repoURL, o, append(full, args...)...)
}

// promisorRemote names the remote FetchFile defines only on the command line
// (promisorArgs), never in the cache repository's config, so the URL and any
// credentials in it stay off the disk. Git passes -c settings on to the fetch
// it runs to download a missing blob.
const promisorRemote = "artio"

// promisorArgs defines promisorRemote as repoURL, a promisor remote: one git
// may download missing objects from.
func promisorArgs(repoURL string) []string {
	r := "remote." + promisorRemote + "."
	return []string{"-c", r + "url=" + repoURL, "-c", r + "promisor=true"}
}

// clearStaleLocks removes the lock files a git killed mid-command, as at the
// timeout, leaves in a cache repository's git directory; git refuses to run
// there while they exist. The caller holds the repository's own lock, so no
// git is running there and every such file is stale.
func clearStaleLocks(dir string) error {
	gitDir := filepath.Join(dir, ".git")
	if !exists(gitDir) {
		gitDir = dir // a bare repository
	}
	locks, err := filepath.Glob(filepath.Join(gitDir, "*.lock"))
	if err != nil {
		return err
	}
	for _, l := range locks {
		if err := os.Remove(l); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("clear stale git lock: %w", err)
		}
	}
	return nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	c.httpOnce.Do(func() {
		c.httpDef = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}
	})
	return c.httpDef
}

func (c *Client) get(ctx context.Context, u, accept string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, &safeError{msg: redactURL(err.Error()), cause: err}
	}
	req.Header.Set("User-Agent", "artio")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, &safeError{msg: redactURL(err.Error()), cause: err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", redactURL(u), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("GET %s: body exceeds %d bytes", redactURL(u), maxBody)
	}
	return body, nil
}

// HTTPGet fetches u and returns its body; only status 200 and bodies up to
// 5 MiB are accepted.
func (c *Client) HTTPGet(ctx context.Context, u string) ([]byte, error) {
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return nil, invalid("unsupported url %q", redactURL(u))
	}
	return c.get(ctx, u, "")
}

// NPMLatest returns the version npm's registry serves as "latest" for pkg.
func (c *Client) NPMLatest(ctx context.Context, pkg string) (string, error) {
	if len(pkg) > 214 || !npmName.MatchString(pkg) {
		return "", invalid("npm package name %q", pkg)
	}
	reg := c.NPMRegistry
	if reg == "" {
		reg = "https://registry.npmjs.org"
	}
	segs := strings.Split(pkg, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	u := strings.TrimRight(reg, "/") + "/" + strings.Join(segs, "/") + "/latest"
	body, err := c.get(ctx, u, "application/json")
	if err != nil {
		return "", err
	}
	var doc struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", fmt.Errorf("npm %s: %w", pkg, err)
	}
	if doc.Version == "" {
		return "", fmt.Errorf("npm %s: empty version", pkg)
	}
	return doc.Version, nil
}
