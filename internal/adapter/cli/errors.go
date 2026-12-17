package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// Process exit codes.
const (
	exitOK       = 0
	exitFailure  = 1
	exitUsage    = 2
	exitNotFound = 3
	exitUnsupp   = 4
	exitConflict = 5
	exitCommand  = 6
)

// ExitCode maps an error to the process exit code.
func ExitCode(err error) int {
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, domain.ErrInvalidArgument):
		return exitUsage
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrToolNotDetected):
		return exitNotFound
	case errors.Is(err, domain.ErrNotSupported), errors.Is(err, domain.ErrReadOnly):
		return exitUnsupp
	case errors.Is(err, domain.ErrConflict):
		return exitConflict
	case errors.Is(err, domain.ErrCommandFailed), errors.Is(err, domain.ErrBinaryNotFound):
		return exitCommand
	default:
		return exitFailure
	}
}

// usageErr builds an error that exits with code 2.
func usageErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", domain.ErrInvalidArgument, fmt.Sprintf(format, a...))
}

// exactArgs is cobra.ExactArgs whose failure exits with code 2.
func exactArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return usageErr("%q takes %d argument(s), got %d", cmd.CommandPath(), n, len(args))
		}
		return nil
	}
}

// noArgs is cobra.NoArgs whose failure exits with code 2.
func noArgs(cmd *cobra.Command, args []string) error { return exactArgs(0)(cmd, args) }

// rangeArgs is cobra.RangeArgs whose failure exits with code 2.
func rangeArgs(lo, hi int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < lo || len(args) > hi {
			return usageErr("%q takes %d to %d argument(s), got %d", cmd.CommandPath(), lo, hi, len(args))
		}
		return nil
	}
}

// groupRunE is the RunE of commands that only group subcommands: with no
// arguments it prints help, with one it is an unknown subcommand (exit 2).
func groupRunE(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usageErr("unknown command %q for %q", args[0], cmd.CommandPath())
	}
	return cmd.Help()
}

// newGroup returns a command that only groups subcommands.
func newGroup(use, short string) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: cobra.ArbitraryArgs, RunE: groupRunE}
}
