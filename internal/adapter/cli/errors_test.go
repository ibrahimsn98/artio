package cli

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestExitCode_Mapping(t *testing.T) {
	cmdErr := &domain.CommandError{Cmd: []string{"claude", "plugin"}, ExitCode: 1, Stderr: "boom"}
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, 0},
		{"invalid argument", domain.ErrInvalidArgument, 2},
		{"not found", domain.ErrNotFound, 3},
		{"tool not detected", domain.ErrToolNotDetected, 3},
		{"not supported", domain.ErrNotSupported, 4},
		{"read only", domain.ErrReadOnly, 4},
		{"conflict", domain.ErrConflict, 5},
		{"command failed", domain.ErrCommandFailed, 6},
		{"binary not found", domain.ErrBinaryNotFound, 6},
		{"command error", cmdErr, 6},
		{"wrapped command error", fmt.Errorf("install: %w", cmdErr), 6},
		{"wrapped invalid", fmt.Errorf("x: %w", domain.ErrInvalidArgument), 2},
		{"wrapped not found", fmt.Errorf("x: %w", domain.ErrNotFound), 3},
		{"wrapped not supported", fmt.Errorf("x: %w", domain.ErrNotSupported), 4},
		{"wrapped conflict", fmt.Errorf("x: %w", domain.ErrConflict), 5},
		{"joined", errors.Join(errors.New("a"), domain.ErrConflict), 5},
		{"other", errors.New("boom"), 1},
		{"canceled", context.Canceled, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExitCode(tt.err); got != tt.want {
				t.Fatalf("ExitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestUsageErrorsExit2(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{
		{"--bogus"},
		{"nope"},
		{"version", "extra"},
		{"tools", "--bogus"},
		{"config", "set", "onlykey"},
		{"config", "nope"},
		{"-o", "yaml", "version"},
		{"--tool", "vim", "version"},
	} {
		err := h.run(args...)
		if err == nil {
			t.Fatalf("%v: want error", args)
		}
		if got := ExitCode(err); got != 2 {
			t.Errorf("%v: exit %d (%v), want 2", args, got, err)
		}
	}
}
