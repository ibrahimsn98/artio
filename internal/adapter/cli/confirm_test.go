package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

var bg = context.Background()

func TestConfirm_NonTTYRequiresYes(t *testing.T) {
	d := Deps{In: strings.NewReader("y\n"), Err: &bytes.Buffer{}, IsTTY: false}
	ok, err := confirm(bg, d, false, "Remove?")
	if err == nil || ok {
		t.Fatalf("confirm = %v, %v; want error", ok, err)
	}
	if !strings.Contains(err.Error(), "use --yes to confirm in non-interactive mode") {
		t.Fatalf("err = %v", err)
	}
	if ExitCode(err) != 2 {
		t.Fatalf("exit = %d, want 2", ExitCode(err))
	}
	if ok, err := confirm(bg, d, true, "Remove?"); err != nil || !ok {
		t.Fatalf("--yes: %v, %v", ok, err)
	}
}

func TestConfirm_Answers(t *testing.T) {
	for in, want := range map[string]bool{"y\n": true, "yes\n": true, "YES\n": true, "n\n": false, "no\n": false, "\n": false} {
		errOut := &bytes.Buffer{}
		d := Deps{In: strings.NewReader(in), Err: errOut, IsTTY: true}
		got, err := confirm(bg, d, false, "Remove?")
		if err != nil || got != want {
			t.Errorf("input %q: got %v, %v; want %v", in, got, err, want)
		}
		if !strings.Contains(errOut.String(), "Remove? [y/N]") {
			t.Errorf("prompt not written: %q", errOut.String())
		}
	}
}

func TestConfirm_EOFIsNotANo(t *testing.T) {
	d := Deps{In: strings.NewReader(""), Err: &bytes.Buffer{}, IsTTY: true}
	ok, err := confirm(bg, d, false, "Remove?")
	if ok || err == nil || !strings.Contains(err.Error(), "use --yes to confirm in non-interactive mode") {
		t.Fatalf("got %v, %v", ok, err)
	}
	if ExitCode(err) != 2 {
		t.Fatalf("exit = %d, want 2", ExitCode(err))
	}
}

func TestConfirm_CancelledContextUnblocks(t *testing.T) {
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	ctx, cancel := context.WithCancel(bg)
	d := Deps{In: pr, Err: &bytes.Buffer{}, IsTTY: true}
	done := make(chan error, 1)
	go func() { _, err := confirm(ctx, d, false, "Remove?"); done <- err }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("confirm did not return after cancel")
	}
}

func TestConfirmOrAbort(t *testing.T) {
	mk := func(in string) Deps { return Deps{In: strings.NewReader(in), Err: &bytes.Buffer{}, IsTTY: true} }
	if err := confirmOrAbort(bg, mk("y\n"), false, "p"); err != nil {
		t.Fatalf("y: %v", err)
	}
	if err := confirmOrAbort(bg, mk("yes\n"), false, "p"); err != nil {
		t.Fatalf("yes: %v", err)
	}
	if err := confirmOrAbort(bg, mk("n\n"), false, "p"); !errors.Is(err, errAborted) || ExitCode(err) != 1 {
		t.Fatalf("n: %v exit %d", err, ExitCode(err))
	}
	if err := confirmOrAbort(bg, mk(""), true, "p"); err != nil {
		t.Fatalf("--yes: %v", err)
	}
	if err := confirmOrAbort(bg, mk(""), false, "p"); ExitCode(err) != 2 {
		t.Fatalf("eof: %v", err)
	}
	ctx, cancel := context.WithCancel(bg)
	cancel()
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	if err := confirmOrAbort(ctx, Deps{In: pr, Err: &bytes.Buffer{}, IsTTY: true}, false, "p"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}
