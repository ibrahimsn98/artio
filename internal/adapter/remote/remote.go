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
	scpLike  = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._-]+:[^:\s]\S*$`)
	hexSHA   = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	npmName  = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)
	dirLocks sync.Map // dir -> *sync.Mutex
)

// Client talks to git remotes, HTTP endpoints and the npm registry.
type Client struct {
	Runner      execx.Runner
	Git         string        // git binary, "git" when empty
	HTTP        *http.Client  // default client when nil
	NPMRegistry string        // "https://registry.npmjs.org" when empty
	CacheDir    string        // parent of per-repo fetch directories
	Timeout     time.Duration // per call; 15s when zero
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
		return invalid("repository url %q", u)
	}
	lower := strings.ToLower(u)
	for _, p := range []string{"https://", "http://", "ssh://", "git://", "file://"} {
		if strings.HasPrefix(lower, p) {
			return nil
		}
	}
	if scpLike.MatchString(u) {
		return nil
	}
	return invalid("unsupported repository url %q", u)
}

func validateRef(ref string) error {
	if strings.HasPrefix(ref, "-") || hasSpaceOrControl(ref) {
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
	if path.Clean(p) == "." {
		return invalid("path %q", p)
	}
	return nil
}

func refOrHead(ref string) string {
	if ref == "" {
		return "HEAD"
	}
	return ref
}

func (c *Client) git(ctx context.Context, args ...string) (string, error) {
	full := append([]string{"-c", "protocol.ext.allow=never"}, args...)
	res, err := c.Runner.Run(ctx, execx.Cmd{
		Path: c.gitBin(), Args: full, Env: []string{"GIT_TERMINAL_PROMPT=0"}, Timeout: c.timeout(),
	})
	return res.Stdout, err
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
	out, err := c.git(ctx, "ls-remote", repoURL, refOrHead(ref))
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s: %w", repoURL, err)
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return "", fmt.Errorf("%w: ref %q not found in %s", domain.ErrNotFound, refOrHead(ref), repoURL)
	}
	if !hexSHA.MatchString(fields[0]) {
		return "", fmt.Errorf("git ls-remote %s: unexpected output %q", repoURL, fields[0])
	}
	return fields[0], nil
}

func notFoundStderr(err error) bool {
	var ee *execx.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	s := ee.Stderr
	return strings.Contains(s, "does not exist in") || strings.Contains(s, "exists on disk, but not in") ||
		strings.Contains(s, "couldn't find remote ref")
}

// FetchFile shallow-fetches ref (HEAD when empty) into the cache and returns
// the content of path at that commit together with the commit sha.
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
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()

	sum := sha256.Sum256([]byte(repoURL))
	base, err := filepath.Abs(c.CacheDir)
	if err != nil {
		return nil, "", err
	}
	dir := filepath.Join(base, hex.EncodeToString(sum[:])[:16])
	if err := os.MkdirAll(base, 0o750); err != nil {
		return nil, "", err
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
		return nil, "", fmt.Errorf("lock %s: %w", dir, err)
	}
	defer func() { _ = fl.Unlock() }()

	if !exists(filepath.Join(dir, ".git")) && !exists(filepath.Join(dir, "HEAD")) {
		if _, err := c.git(ctx, "init", "--quiet", dir); err != nil {
			return nil, "", fmt.Errorf("git init: %w", err)
		}
	}
	if _, err := c.git(ctx, "-C", dir, "fetch", "--quiet", "--depth", "1", "--no-tags", repoURL, refOrHead(ref)); err != nil {
		if notFoundStderr(err) {
			return nil, "", fmt.Errorf("%w: ref %q in %s", domain.ErrNotFound, refOrHead(ref), repoURL)
		}
		return nil, "", fmt.Errorf("git fetch %s: %w", repoURL, err)
	}
	out, err := c.git(ctx, "-C", dir, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return nil, "", fmt.Errorf("git rev-parse: %w", err)
	}
	sha := strings.TrimSpace(out)
	if !hexSHA.MatchString(sha) {
		return nil, "", fmt.Errorf("git rev-parse: unexpected output %q", sha)
	}
	content, err := c.git(ctx, "-C", dir, "show", "FETCH_HEAD:"+p)
	if err != nil {
		if notFoundStderr(err) {
			return nil, "", fmt.Errorf("%w: %s in %s", domain.ErrNotFound, p, repoURL)
		}
		return nil, "", fmt.Errorf("git show %s: %w", p, err)
	}
	return []byte(content), sha, nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}
}

func (c *Client) get(ctx context.Context, u, accept string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "artio")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", u, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("GET %s: body exceeds %d bytes", u, maxBody)
	}
	return body, nil
}

// HTTPGet fetches u and returns its body; only status 200 and bodies up to
// 5 MiB are accepted.
func (c *Client) HTTPGet(ctx context.Context, u string) ([]byte, error) {
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return nil, invalid("unsupported url %q", u)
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
