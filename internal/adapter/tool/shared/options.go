package shared

import (
	"context"
	"os/exec"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// Remote answers update-check questions about upstream sources. It is
// implemented by *remote.Client.
type Remote interface {
	// LsRemote returns the commit sha ref (HEAD when empty) points to.
	LsRemote(ctx context.Context, repoURL, ref string) (string, error)
	// FetchFile returns path at ref (HEAD when empty) and that commit's sha.
	// Symlinks in path are followed as in a checkout while they stay in
	// root, a directory of the repository ("." for all of it). A path that
	// leads to no regular file at that commit gives an error wrapping
	// domain.ErrNotFound with the sha still returned; a missing ref gives
	// domain.ErrNotFound and no sha. A file over the client's size limit
	// fails the call.
	FetchFile(ctx context.Context, repoURL, ref, root, path string) ([]byte, string, error)
	// FetchFiles is FetchFile for several files of one commit, fetched once,
	// with the whole repository as root. It returns the files found, by
	// path, and the commit's sha: a path that leads to no regular file at
	// that commit is left out. A missing ref gives domain.ErrNotFound and no
	// sha. A file over the client's size limit for one file, or files over
	// its limit for one read, fail the whole call.
	FetchFiles(ctx context.Context, repoURL, ref string, paths []string) (map[string][]byte, string, error)
	// ListTree lists the files under dirs at a commit, by repository path,
	// with their git object ids, and downloads no file content; ref is
	// fetched as FetchFiles fetches it. An entry that is not a regular file
	// (a symlink, a submodule) is listed with an empty id. "." stands for
	// the whole tree. A directory reached through symlinks that stay in the
	// repository lists the files it leads to, under the path asked for.
	ListTree(ctx context.Context, repoURL, ref string, dirs []string) (map[string]string, error)
	// HTTPGet returns the body of a 200 response.
	HTTPGet(ctx context.Context, url string) ([]byte, error)
	// NPMLatest returns the latest published version of an npm package.
	NPMLatest(ctx context.Context, pkg string) (string, error)
}

// Options configures a tool adapter.
type Options struct {
	// Home is the user's home directory.
	Home string
	// ConfigDir overrides the tool's config directory when non-empty.
	ConfigDir string
	// Binary overrides the tool's executable when non-empty.
	Binary string
	// Getenv reads environment variables (os.Getenv in production).
	Getenv func(string) string
	// Runner runs tool CLIs; nil means execx.OSRunner.
	Runner execx.Runner
	// Remote serves update checks.
	Remote Remote
	// Timeout bounds each tool CLI run; zero means
	// domain.DefaultCommandTimeout.
	Timeout time.Duration
	// LookPath finds executables on PATH; nil means exec.LookPath.
	LookPath func(string) (string, error)
	// Env holds extra KEY=VALUE pairs for the tool CLI that RunCLI runs,
	// added to the inherited environment (e.g. CLAUDE_CONFIG_DIR). Never
	// put secrets here.
	Env []string
}

func (o Options) runner() execx.Runner {
	if o.Runner != nil {
		return o.Runner
	}
	return execx.OSRunner{}
}

func (o Options) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return domain.DefaultCommandTimeout
}

func (o Options) lookPath(name string) (string, error) {
	if o.LookPath != nil {
		return o.LookPath(name)
	}
	return exec.LookPath(name)
}
