package shared

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// RunCLI runs bin with args under the Options timeout and with Options.Env
// added to the environment, feeding it stdin (an empty reader when stdin is
// ""). The result records the command (never stdin, which is where secrets
// go) and the last 4 KiB of its combined output, also when the command
// fails. An empty or vanished bin gives domain.ErrBinaryNotFound and a
// non-zero exit a *domain.CommandError.
func RunCLI(ctx context.Context, o Options, bin string, args []string, stdin string) (domain.OpResult, error) {
	return run(ctx, o, execx.Cmd{Path: bin, Args: args, Stdin: stdin, Env: o.Env})
}

// run is RunCLI for a prepared command; it fills in the timeout.
func run(ctx context.Context, o Options, c execx.Cmd) (domain.OpResult, error) {
	if c.Path == "" {
		return domain.OpResult{}, domain.ErrBinaryNotFound
	}
	c.Timeout = o.timeout()
	res, err := o.runner().Run(ctx, c)
	out := domain.OpResult{
		Commands: [][]string{append([]string{c.Path}, c.Args...)},
		Output:   domain.TailOutput(res.Stdout + res.Stderr),
	}
	if err == nil {
		return out, nil
	}
	var ee *execx.ExitError
	switch {
	case errors.As(err, &ee):
		return out, &domain.CommandError{Cmd: ee.Cmd, ExitCode: ee.ExitCode, Stderr: domain.TailOutput(ee.Stderr)}
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return out, fmt.Errorf("%w: %w", domain.ErrBinaryNotFound, err)
	default:
		return out, err // the runner's errors already name the command
	}
}

// AppendResult adds r's commands and output to dst, for an action that runs
// more than one command.
func AppendResult(dst *domain.OpResult, r domain.OpResult) {
	dst.Commands = append(dst.Commands, r.Commands...)
	dst.Output = domain.TailOutput(dst.Output + r.Output)
}
