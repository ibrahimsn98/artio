package shared

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

func TestRunCLI_Success(t *testing.T) {
	rec := &recorder{reply: func(execx.Cmd) (execx.Result, error) {
		return execx.Result{Stdout: "installed\n", Stderr: "warning: x\n"}, nil
	}}
	o := Options{Runner: rec, Timeout: 90 * time.Second}
	args := []string{"mcp", "add-json", "srv", "-", "--scope", "user"}
	res, err := RunCLI(context.Background(), o, "/bin/claude", args, `{"env":{"TOKEN":"s3cret"}}`)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{append([]string{"/bin/claude"}, args...)}
	if len(res.Commands) != 1 || !slices.Equal(res.Commands[0], want[0]) {
		t.Fatalf("Commands = %v, want %v", res.Commands, want)
	}
	if res.Output != "installed\nwarning: x\n" {
		t.Fatalf("Output = %q", res.Output)
	}
	c := rec.calls()[0]
	if c.Path != "/bin/claude" || !slices.Equal(c.Args, args) || c.Timeout != 90*time.Second {
		t.Fatalf("cmd = %+v", c)
	}
	if c.Stdin != `{"env":{"TOKEN":"s3cret"}}` {
		t.Fatalf("stdin = %q", c.Stdin)
	}
	for _, cmd := range res.Commands {
		if strings.Contains(strings.Join(cmd, " "), "s3cret") {
			t.Fatal("stdin leaked into Commands")
		}
	}
}

func TestRunCLI_DefaultTimeout(t *testing.T) {
	rec := &recorder{}
	if _, err := RunCLI(context.Background(), Options{Runner: rec}, "/bin/x", nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := rec.calls()[0].Timeout; got != 2*time.Minute {
		t.Fatalf("timeout = %v, want 2m", got)
	}
}

func TestRunCLI_ForwardsEnv(t *testing.T) {
	rec := &recorder{}
	o := Options{Runner: rec, Env: []string{"CLAUDE_CONFIG_DIR=/opt/claude"}}
	if _, err := RunCLI(context.Background(), o, "/bin/claude", []string{"plugin", "list"}, ""); err != nil {
		t.Fatal(err)
	}
	if got := rec.calls()[0].Env; !slices.Equal(got, []string{"CLAUDE_CONFIG_DIR=/opt/claude"}) {
		t.Fatalf("Env = %q, want the Options env", got)
	}

	rec = &recorder{}
	if _, err := RunCLI(context.Background(), Options{Runner: rec}, "/bin/claude", nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := rec.calls()[0].Env; len(got) != 0 {
		t.Fatalf("Env = %q, want none (the inherited environment only)", got)
	}
}

func TestRunCLI_TailsOutput(t *testing.T) {
	long := strings.Repeat("a", domain.MaxOutputBytes) + "END"
	fake := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: long}}}}
	res, err := RunCLI(context.Background(), Options{Runner: fake}, "/bin/x", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Output) != domain.MaxOutputBytes || !strings.HasSuffix(res.Output, "END") {
		t.Fatalf("Output has %d bytes, suffix %q", len(res.Output), res.Output[len(res.Output)-3:])
	}
}

func TestRunCLI_MapsExitError(t *testing.T) {
	fake := &execxtest.Fake{Responses: []execxtest.FakeResponse{{
		Result: execx.Result{Stdout: "partial\n", Stderr: "error: plugin not found\n", ExitCode: 3},
		Err: &execx.ExitError{
			Cmd: []string{"/bin/claude", "plugin", "update", "x@y"}, ExitCode: 3,
			Stderr: "error: plugin not found\n",
		},
	}}}
	res, err := RunCLI(context.Background(), Options{Runner: fake}, "/bin/claude", []string{"plugin", "update", "x@y"}, "")
	var ce *domain.CommandError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %T %v, want *domain.CommandError", err, err)
	}
	if !errors.Is(err, domain.ErrCommandFailed) {
		t.Fatal("err does not match ErrCommandFailed")
	}
	if ce.ExitCode != 3 || ce.Stderr != "error: plugin not found\n" ||
		!slices.Equal(ce.Cmd, []string{"/bin/claude", "plugin", "update", "x@y"}) {
		t.Fatalf("CommandError = %+v", ce)
	}
	if len(res.Commands) != 1 || res.Output != "partial\nerror: plugin not found\n" {
		t.Fatalf("result = %+v, want the command and its output kept", res)
	}
}

func TestRunCLI_NoBinary(t *testing.T) {
	fake := &execxtest.Fake{}
	_, err := RunCLI(context.Background(), Options{Runner: fake}, "", []string{"plugin", "list"}, "")
	if !errors.Is(err, domain.ErrBinaryNotFound) {
		t.Fatalf("err = %v, want ErrBinaryNotFound", err)
	}
	if len(fake.CallLog()) != 0 {
		t.Fatal("runner called without a binary")
	}
}

func TestRunCLI_VanishedBinary(t *testing.T) {
	for _, cause := range []error{exec.ErrNotFound, fs.ErrNotExist} {
		fake := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Err: fmt.Errorf("run /gone: %w", cause)}}}
		_, err := RunCLI(context.Background(), Options{Runner: fake}, "/gone", nil, "")
		if !errors.Is(err, domain.ErrBinaryNotFound) {
			t.Fatalf("cause %v: err = %v, want ErrBinaryNotFound", cause, err)
		}
	}
}

func TestRunCLI_OtherErrorWrapped(t *testing.T) {
	fake := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Err: context.Canceled}}}
	_, err := RunCLI(context.Background(), Options{Runner: fake}, "/bin/x", nil, "")
	if !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrCommandFailed) {
		t.Fatalf("err = %v", err)
	}
}

func TestAppendResult(t *testing.T) {
	dst := domain.OpResult{Commands: [][]string{{"a", "1"}}, Output: "first\n"}
	AppendResult(&dst, domain.OpResult{Commands: [][]string{{"b"}, {"c"}}, Output: "second\n"})
	if want := [][]string{{"a", "1"}, {"b"}, {"c"}}; !reflect.DeepEqual(dst.Commands, want) {
		t.Errorf("Commands = %q, want %q", dst.Commands, want)
	}
	if dst.Output != "first\nsecond\n" {
		t.Errorf("Output = %q, want both in order", dst.Output)
	}

	// The joined output is cut again: each part may be as long as allowed.
	long := strings.Repeat("x", domain.MaxOutputBytes)
	AppendResult(&dst, domain.OpResult{Output: long})
	if dst.Output != long {
		t.Errorf("Output has %d bytes, want the last %d", len(dst.Output), domain.MaxOutputBytes)
	}
}
