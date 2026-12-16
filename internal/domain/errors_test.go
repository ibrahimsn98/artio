package domain

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCommandError_Is(t *testing.T) {
	err := error(&CommandError{Cmd: []string{"claude", "plugin", "list"}, ExitCode: 2, Stderr: "boom\nlast line\n"})
	if !errors.Is(err, ErrCommandFailed) {
		t.Fatal("want Is(ErrCommandFailed)")
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatal("must not match ErrNotFound")
	}
	want := "claude plugin list exited 2: last line"
	if err.Error() != want {
		t.Fatalf("got %q want %q", err.Error(), want)
	}
	var ce *CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 2 {
		t.Fatal("errors.As failed")
	}
}

func TestTailOutput(t *testing.T) {
	if got := TailOutput("short"); got != "short" {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("a", 5000)
	if got := TailOutput(long); len(got) != 4096 {
		t.Fatalf("len %d", len(got))
	}
	// multi-byte rune straddling the cut must not yield invalid UTF-8
	s := "é" + strings.Repeat("a", 4095) // 2+4095 = 4097 bytes; cut lands inside é
	got := TailOutput(s)
	if !utf8.ValidString(got) || len(got) > 4096 {
		t.Fatalf("invalid or too long: %d valid=%v", len(got), utf8.ValidString(got))
	}
	if got != strings.Repeat("a", 4095) {
		t.Fatal("unexpected tail")
	}
}
