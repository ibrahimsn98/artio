// Package domain holds artio's pure domain types.
package domain

import (
	"errors"
	"strconv"
	"strings"
)

// Sentinel errors shared across layers.
var (
	// ErrNotSupported marks an action a tool does not support.
	ErrNotSupported = errors.New("not supported")
	// ErrNotFound marks a resource that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict marks a resource that already exists or is in a conflicting state.
	ErrConflict = errors.New("conflict")
	// ErrToolNotDetected marks a tool that is not installed or configured.
	ErrToolNotDetected = errors.New("tool not detected")
	// ErrInvalidArgument marks input that fails validation.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrReadOnly marks a resource that cannot be modified.
	ErrReadOnly = errors.New("read-only")
	// ErrBinaryNotFound marks a missing tool executable.
	ErrBinaryNotFound = errors.New("binary not found")
	// ErrCommandFailed marks a tool command that exited unsuccessfully.
	ErrCommandFailed = errors.New("command failed")
)

// CommandError reports a failed tool command.
type CommandError struct {
	Cmd      []string
	ExitCode int
	Stderr   string
}

// Error formats as "<cmd> exited <code>: <last stderr line>".
func (e *CommandError) Error() string {
	last := ""
	lines := strings.Split(strings.TrimSpace(e.Stderr), "\n")
	if len(lines) > 0 {
		last = strings.TrimSpace(lines[len(lines)-1])
	}
	return strings.Join(e.Cmd, " ") + " exited " + strconv.Itoa(e.ExitCode) + ": " + last
}

// Is reports whether target is ErrCommandFailed.
func (e *CommandError) Is(target error) bool { return target == ErrCommandFailed }
