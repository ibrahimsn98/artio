// Package remote answers "what is the latest version upstream?" for update
// checks: git refs and files, plain HTTP and npm's latest version. It never
// touches any tool's files.
package remote

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	// MaxFileBytes is the largest file one read from a git repository
	// returns: maxBody, as for an HTTP body, when zero. MaxReadBytes is the
	// most it returns in all: 64 MiB when zero.
	MaxFileBytes int64
	MaxReadBytes int64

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

// validateDir is validatePath, also allowing "." for the repository's root.
func validateDir(d string) error {
	if d == "." {
		return nil
	}
	return validatePath(d)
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

// LsRemote returns the commit sha that ref (HEAD when empty) points to. When
// ref matches several refs it takes the first git lists, a branch before a
// tag. An annotated tag is an object of its own: ls-remote lists the commit
// it points to as "<tag>^{}", asked for alongside ref, and that commit is the
// answer, as in fetchCommit.
func (c *Client) LsRemote(ctx context.Context, repoURL, ref string) (string, error) {
	if err := validateURL(repoURL); err != nil {
		return "", err
	}
	if err := validateRef(ref); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	args := []string{"ls-remote", repoURL, refOrHead(ref)}
	if ref != "" {
		args = append(args, ref+"^{}")
	}
	out, err := c.git(ctx, repoURL, args...)
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s: %w", redactURL(repoURL), err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	first := strings.Fields(lines[0])
	if len(first) == 0 {
		return "", fmt.Errorf("%w: ref %q not found in %s", domain.ErrNotFound, refOrHead(ref), redactURL(repoURL))
	}
	sha := first[0]
	if len(first) > 1 {
		for _, l := range lines[1:] {
			if f := strings.Fields(l); len(f) == 2 && f[1] == first[1]+"^{}" {
				sha = f[0]
				break
			}
		}
	}
	if !hexSHA.MatchString(sha) {
		return "", fmt.Errorf("git ls-remote %s: unexpected output %q", redactURL(repoURL), tail(sha))
	}
	return sha, nil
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
// file read, so a large repository costs little more than a small one. A
// server without filter support sends the whole commit instead. A ref that
// is a full commit sha already in the cache is not fetched again. It reads
// as FetchFiles does, within the same limits.
//
// Symlinks are followed as FetchFiles follows them, while they stay in root:
// a directory of the repository, or "." for all of it.
//
// A path that leads to no regular file at that commit gives an error
// wrapping domain.ErrNotFound with the sha still returned; a missing ref
// gives domain.ErrNotFound and no sha. The timeout bounds the git work, not
// the wait for another call on the same repository.
func (c *Client) FetchFile(ctx context.Context, repoURL, ref, root, p string) ([]byte, string, error) {
	files, sha, err := c.fetchFiles(ctx, repoURL, ref, root, []string{p})
	if err != nil {
		return nil, "", err
	}
	content, ok := files[p]
	if !ok {
		return nil, sha, fmt.Errorf("%w: %s in %s", domain.ErrNotFound, p, redactURL(repoURL))
	}
	return content, sha, nil
}

// FetchFiles is FetchFile for several files of one commit: it fetches the
// commit once, downloads the content of the files not yet in the cache in one
// request, reads them with one git process, and returns the files by path
// with the commit sha. A missing ref gives domain.ErrNotFound and no sha.
//
// A symlink in any part of a path is followed as in a checkout, when it
// stays in the repository. A path that leads to no regular file at that
// commit is left out.
//
// Nothing is read when a file is larger than MaxFileBytes, or the files
// together than MaxReadBytes: the call fails, naming what is too large.
func (c *Client) FetchFiles(ctx context.Context, repoURL, ref string, paths []string) (map[string][]byte, string, error) {
	return c.fetchFiles(ctx, repoURL, ref, ".", paths)
}

// fetchFiles is FetchFiles, following symlinks only while they stay in root
// (see FetchFile).
func (c *Client) fetchFiles(ctx context.Context, repoURL, ref, root string, paths []string) (map[string][]byte, string, error) {
	if err := validateURL(repoURL); err != nil {
		return nil, "", err
	}
	if err := validateRef(ref); err != nil {
		return nil, "", err
	}
	if err := validateDir(root); err != nil {
		return nil, "", err
	}
	for _, p := range paths {
		if err := validatePath(p); err != nil {
			return nil, "", err
		}
	}
	var (
		files map[string][]byte
		sha   string
	)
	err := c.inCache(ctx, repoURL, func(ctx context.Context, dir string) error {
		commit, err := c.fetchCommit(ctx, repoURL, dir, ref)
		if err != nil {
			return err
		}
		blobs, err := c.listFiles(ctx, repoURL, dir, commit, root, paths)
		if err != nil {
			return err
		}
		oids := slices.Sorted(maps.Values(blobs))
		oids = slices.Compact(oids)
		sizes, err := c.blobSizes(ctx, repoURL, dir, oids)
		if err != nil {
			return err
		}
		if err := c.checkSizes(blobs, sizes); err != nil {
			return err
		}
		content, err := c.readBlobs(ctx, repoURL, dir, oids)
		if err != nil {
			return err
		}
		files = make(map[string][]byte, len(blobs))
		for p, oid := range blobs {
			files[p] = content[oid]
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
//
// A directory reached through a symlink lists the files it leads to, under
// the path asked for, when that stays in the repository. Symlinks below a
// directory are only listed.
func (c *Client) ListTree(ctx context.Context, repoURL, ref string, dirs []string) (map[string]string, error) {
	if err := validateURL(repoURL); err != nil {
		return nil, err
	}
	if err := validateRef(ref); err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if err := validateDir(d); err != nil {
			return nil, err
		}
	}
	if len(dirs) == 0 {
		return map[string]string{}, nil
	}
	var files map[string]string
	err := c.inCache(ctx, repoURL, func(ctx context.Context, dir string) error {
		commit, err := c.fetchCommit(ctx, repoURL, dir, ref)
		if err != nil {
			return err
		}
		files, err = c.listDirs(ctx, repoURL, dir, commit, dirs)
		return err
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
	// ^{commit}: an annotated tag is an object of its own; what a tool checks
	// out, and what the update check compares, is the commit it points to.
	out, err := c.cacheGit(ctx, repoURL, dir, "rev-parse", "FETCH_HEAD^{commit}")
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

// listFiles maps each of paths that leads to a regular file at commit to its
// blob id, following symlinks that stay in root.
func (c *Client) listFiles(ctx context.Context, repoURL, dir, commit, root string, paths []string) (map[string]string, error) {
	found, err := c.follow(ctx, repoURL, dir, commit, root, paths)
	if err != nil {
		return nil, err
	}
	blobs := make(map[string]string, len(found))
	for p, e := range found {
		if e.regular() {
			blobs[p] = e.oid
		}
	}
	return blobs, nil
}

// listDirs lists the files under dirs at commit (see ListTree). Git has no
// empty directory, so one that lists nothing is either missing or reached
// through a symlink: only those are looked up again.
func (c *Client) listDirs(ctx context.Context, repoURL, dir, commit string, dirs []string) (map[string]string, error) {
	entries, err := c.lsTree(ctx, repoURL, dir, commit, true, dirs)
	if err != nil {
		return nil, err
	}
	files := make(map[string]string, len(entries))
	full := map[string]bool{".": true} // directories with something in them
	for p, e := range entries {
		files[p] = e.fileID()
		for d := path.Dir(p); !full[d]; d = path.Dir(d) {
			full[d] = true
		}
	}
	empty := slices.DeleteFunc(slices.Clone(dirs), func(d string) bool { return full[d] })
	found, err := c.follow(ctx, repoURL, dir, commit, ".", empty)
	if err != nil {
		return nil, err
	}
	var targets []string
	for _, e := range found {
		targets = append(targets, e.path)
	}
	slices.Sort(targets)
	linked, err := c.lsTree(ctx, repoURL, dir, commit, true, slices.Compact(targets))
	if err != nil {
		return nil, err
	}
	for d, target := range found {
		for p, e := range linked {
			if rel, ok := below(target.path, p); ok {
				files[d+"/"+rel] = e.fileID()
			}
		}
	}
	return files, nil
}

// defaultMaxRead is MaxReadBytes when it is zero.
const defaultMaxRead = 64 << 20

// checkSizes refuses blobs when a file is larger than MaxFileBytes, or the
// distinct blobs together than MaxReadBytes. Files are checked in path
// order, so the error is the same on every call.
func (c *Client) checkSizes(blobs map[string]string, sizes map[string]int64) error {
	maxFile, maxRead := cmp.Or(c.MaxFileBytes, maxBody), cmp.Or(c.MaxReadBytes, defaultMaxRead)
	for _, p := range slices.Sorted(maps.Keys(blobs)) {
		if n := sizes[blobs[p]]; n > maxFile {
			return fmt.Errorf("%s is %s, more than the %s artio reads from one file", p, byteSize(n), byteSize(maxFile))
		}
	}
	var total int64
	for _, n := range sizes {
		total += n
	}
	if total > maxRead {
		return fmt.Errorf("the files read together are %s, more than the %s artio reads at once", byteSize(total), byteSize(maxRead))
	}
	return nil
}

// byteSize writes n in MiB or KiB when it is a whole number of them, else
// in bytes.
func byteSize(n int64) string {
	switch {
	case n > 0 && n%(1<<20) == 0:
		return strconv.FormatInt(n>>20, 10) + " MiB"
	case n > 0 && n%(1<<10) == 0:
		return strconv.FormatInt(n>>10, 10) + " KiB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// blobSizes makes blobs oids available in the cache repository dir,
// downloading those it lacks in one request, and returns their sizes. The
// check for them asks git not to download each one it finds missing; git
// before 2.44 does so anyway, which is slower but leaves nothing to
// download here.
func (c *Client) blobSizes(ctx context.Context, repoURL, dir string, oids []string) (map[string]int64, error) {
	sizes, missing, err := c.checkBlobs(ctx, repoURL, dir, oids)
	if err != nil || len(missing) == 0 {
		return sizes, err
	}
	args := append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--filter=blob:none", promisorRemote}, missing...)
	if _, err := c.cacheGit(ctx, repoURL, dir, args...); err != nil {
		return nil, fmt.Errorf("git fetch %s: %w", redactURL(repoURL), err)
	}
	fetched, still, err := c.checkBlobs(ctx, repoURL, dir, missing)
	if err != nil {
		return nil, err
	}
	if len(still) > 0 {
		return nil, fmt.Errorf("git fetch %s: %d files still missing", redactURL(repoURL), len(still))
	}
	maps.Copy(sizes, fetched)
	return sizes, nil
}

// checkBlobs returns the size of each of blobs oids in the cache repository
// dir, and lists the ones it lacks, in order, without downloading them.
func (c *Client) checkBlobs(ctx context.Context, repoURL, dir string, oids []string) (map[string]int64, []string, error) {
	sizes := make(map[string]int64, len(oids))
	if len(oids) == 0 {
		return sizes, nil, nil
	}
	out, err := c.cacheGitWith(ctx, repoURL, dir, gitOpts{env: []string{noLazyFetch}, stdin: strings.Join(oids, "\n") + "\n"},
		"cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize)")
	if err != nil {
		return nil, nil, fmt.Errorf("git cat-file: %w", err)
	}
	var missing []string
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[1] == "missing" && hexSHA.MatchString(f[0]):
			missing = append(missing, f[0])
		case len(f) == 3 && f[1] == "blob" && hexSHA.MatchString(f[0]):
			n, err := strconv.ParseInt(f[2], 10, 64)
			if err != nil || n < 0 {
				return nil, nil, fmt.Errorf("git cat-file: unexpected output %q", tail(line))
			}
			sizes[f[0]] = n
		default:
			return nil, nil, fmt.Errorf("git cat-file: unexpected output %q", tail(line))
		}
	}
	return sizes, missing, nil
}

// readBlobs reads the content of blobs oids, all in the cache repository
// dir, with one git process that cannot download anything.
func (c *Client) readBlobs(ctx context.Context, repoURL, dir string, oids []string) (map[string][]byte, error) {
	content := make(map[string][]byte, len(oids))
	if len(oids) == 0 {
		return content, nil
	}
	out, err := c.cacheGitWith(ctx, repoURL, dir, gitOpts{env: []string{noLazyFetch}, stdin: strings.Join(oids, "\n") + "\n", local: true},
		"cat-file", "--batch")
	if err != nil {
		return nil, fmt.Errorf("git cat-file: %w", err)
	}
	// Each blob is "<oid> blob <size>\n", its content and "\n".
	for rest := out; rest != ""; {
		header, body, _ := strings.Cut(rest, "\n")
		f := strings.Fields(header)
		if len(f) != 3 || f[1] != "blob" || !hexSHA.MatchString(f[0]) {
			return nil, fmt.Errorf("git cat-file: unexpected output %q", tail(header))
		}
		n, err := strconv.Atoi(f[2])
		if err != nil || n < 0 || n >= len(body) || body[n] != '\n' {
			return nil, fmt.Errorf("git cat-file: unexpected output for %s", f[0])
		}
		content[f[0]] = []byte(body[:n])
		rest = body[n+1:]
	}
	for _, oid := range oids {
		if _, ok := content[oid]; !ok {
			return nil, fmt.Errorf("git cat-file: no content for %s", oid)
		}
	}
	return content, nil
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
