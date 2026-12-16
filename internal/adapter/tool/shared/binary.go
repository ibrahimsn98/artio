package shared

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// versionTimeout bounds a `<bin> --version` probe.
const versionTimeout = 5 * time.Second

// ResolveBinary finds a tool's executable: the Options.Binary override, else
// the first of names found on PATH, else the first of the known absolute
// paths that is an executable file. It returns "" when none is found.
func ResolveBinary(o Options, names []string, known []string) string {
	if o.Binary != "" {
		return o.Binary
	}
	for _, name := range names {
		if p, err := o.lookPath(name); err == nil && p != "" {
			return p
		}
	}
	for _, p := range known {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// versionProbe memoises one binary's `--version` output.
type versionProbe struct {
	mu   sync.Mutex
	done bool
	out  string
}

// versionProbes maps a binary path to its *versionProbe.
var versionProbes sync.Map

// ToolVersion runs `<bin> --version` (5s timeout) once per bin for the life
// of the process and returns parse applied to its trimmed output (stdout, or
// stderr when stdout is empty); a nil parse returns the output as is. A
// failed run gives "" and is memoised too, unless ctx was cancelled. Safe for
// concurrent use.
func ToolVersion(ctx context.Context, o Options, bin string, parse func(string) string) string {
	if bin == "" {
		return ""
	}
	v, _ := versionProbes.LoadOrStore(bin, &versionProbe{})
	p, _ := v.(*versionProbe)
	p.mu.Lock()
	if !p.done {
		out, err := probeVersion(ctx, o, bin)
		if err == nil || ctx.Err() == nil {
			p.out, p.done = out, true
		}
	}
	out := p.out
	p.mu.Unlock()
	if out == "" || parse == nil {
		return out
	}
	return parse(out)
}

func probeVersion(ctx context.Context, o Options, bin string) (string, error) {
	res, err := o.runner().Run(ctx, execx.Cmd{Path: bin, Args: []string{"--version"}, Timeout: versionTimeout})
	if err != nil {
		return "", err
	}
	if out := strings.TrimSpace(res.Stdout); out != "" {
		return out, nil
	}
	return strings.TrimSpace(res.Stderr), nil
}
