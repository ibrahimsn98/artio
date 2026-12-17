package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestConfirm_NonTTYRequiresYes(t *testing.T) {
	d := Deps{In: strings.NewReader("y\n"), Err: &bytes.Buffer{}, IsTTY: false}
	ok, err := confirm(d, false, "Remove?")
	if err == nil || ok {
		t.Fatalf("confirm = %v, %v; want error", ok, err)
	}
	if !strings.Contains(err.Error(), "use --yes to confirm in non-interactive mode") {
		t.Fatalf("err = %v", err)
	}
	if ExitCode(err) != 2 {
		t.Fatalf("exit = %d, want 2", ExitCode(err))
	}
	if ok, err := confirm(d, true, "Remove?"); err != nil || !ok {
		t.Fatalf("--yes: %v, %v", ok, err)
	}
}

func TestConfirm_TTYPrompt(t *testing.T) {
	for in, want := range map[string]bool{"y\n": true, "YES\n": true, "n\n": false, "\n": false, "": false} {
		errOut := &bytes.Buffer{}
		d := Deps{In: strings.NewReader(in), Err: errOut, IsTTY: true}
		got, err := confirm(d, false, "Remove?")
		if err != nil || got != want {
			t.Errorf("input %q: got %v, %v; want %v", in, got, err, want)
		}
		if !strings.Contains(errOut.String(), "Remove? [y/N]") {
			t.Errorf("prompt not written: %q", errOut.String())
		}
	}
}
