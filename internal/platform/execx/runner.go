// Package execx runs external tool CLIs safely: stdin is never inherited,
// a timeout is enforced, and the whole process group is killed on timeout.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Cmd describes a command to run.
type Cmd struct {
	Path    string
	Args    []string
	Env     []string // appended to os.Environ()
	Stdin   string   // empty means an empty reader, never os.Stdin
	Dir     string
	Timeout time.Duration // 0 means no timeout beyond ctx
}

// Result holds the captured output of a finished command.
type Result struct {
	Stdout, Stderr string
	ExitCode       int
}

// ExitError is returned for a non-zero exit and for a timeout (ExitCode -1).
type ExitError struct {
	Cmd      []string
	ExitCode int
	Stderr   string
}

// Error formats the command, exit code and last non-empty stderr line.
func (e *ExitError) Error() string {
	msg := fmt.Sprintf("%s exited %d", strings.Join(e.Cmd, " "), e.ExitCode)
	lines := strings.Split(strings.TrimSpace(e.Stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return msg + ": " + l
		}
	}
	return msg
}

// Runner runs commands.
type Runner interface {
	Run(ctx context.Context, c Cmd) (Result, error)
}

// OSRunner runs commands on the host operating system.
type OSRunner struct{}

// Run executes c, enforcing the timeout and killing the process group on expiry.
func (OSRunner) Run(ctx context.Context, c Cmd) (Result, error) {
	runCtx := ctx
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(runCtx, c.Path, c.Args...) //nolint:gosec // runs tool CLIs by design
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Dir = c.Dir
	cmd.Stdin = strings.NewReader(c.Stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	setProcessGroup(cmd)
	cmd.WaitDelay = 2 * time.Second

	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if err == nil {
		return res, nil
	}
	full := append([]string{c.Path}, c.Args...)
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		res.ExitCode = -1
		return res, &ExitError{Cmd: full, ExitCode: -1, Stderr: "timed out after " + c.Timeout.String()}
	}
	if ctx.Err() != nil {
		res.ExitCode = -1
		return res, fmt.Errorf("run %s: %w", c.Path, ctx.Err())
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		res.ExitCode = ee.ExitCode()
		return res, &ExitError{Cmd: full, ExitCode: res.ExitCode, Stderr: res.Stderr}
	}
	return res, fmt.Errorf("run %s: %w", c.Path, err)
}
