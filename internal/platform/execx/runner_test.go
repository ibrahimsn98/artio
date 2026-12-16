package execx_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

func TestOSRunner_Success(t *testing.T) {
	res, err := execx.OSRunner{}.Run(context.Background(), execx.Cmd{Path: "sh", Args: []string{"-c", "echo hi"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stdout != "hi\n" || res.ExitCode != 0 {
		t.Fatalf("got %+v", res)
	}
}

func TestOSRunner_NonZero(t *testing.T) {
	res, err := execx.OSRunner{}.Run(context.Background(), execx.Cmd{Path: "sh", Args: []string{"-c", "echo bad >&2; exit 3"}})
	var ee *execx.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("want ExitError, got %v", err)
	}
	if ee.ExitCode != 3 || ee.Stderr != "bad\n" || res.Stderr != "bad\n" || res.ExitCode != 3 {
		t.Fatalf("got %+v / %+v", ee, res)
	}
	if want := "sh -c echo bad >&2; exit 3 exited 3: bad"; ee.Error() != want {
		t.Fatalf("Error() = %q, want %q", ee.Error(), want)
	}
}

func TestExitError_EmptyStderr(t *testing.T) {
	e := &execx.ExitError{Cmd: []string{"a", "b"}, ExitCode: 2}
	if e.Error() != "a b exited 2" {
		t.Fatal(e.Error())
	}
}

func TestOSRunner_TimeoutKills(t *testing.T) {
	start := time.Now()
	_, err := execx.OSRunner{}.Run(context.Background(), execx.Cmd{
		Path: "sh", Args: []string{"-c", "sleep 5"}, Timeout: 100 * time.Millisecond,
	})
	if el := time.Since(start); el >= time.Second {
		t.Fatalf("took %v", el)
	}
	var ee *execx.ExitError
	if !errors.As(err, &ee) || ee.ExitCode != -1 || !strings.Contains(ee.Stderr, "timed out after 100ms") {
		t.Fatalf("got %v", err)
	}
}

func TestOSRunner_ParentCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := execx.OSRunner{}.Run(ctx, execx.Cmd{Path: "sh", Args: []string{"-c", "sleep 5"}, Timeout: time.Minute})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestOSRunner_StartFailure(t *testing.T) {
	_, err := execx.OSRunner{}.Run(context.Background(), execx.Cmd{Path: "/nonexistent/artio-bin"})
	var ee *execx.ExitError
	if err == nil || errors.As(err, &ee) {
		t.Fatalf("got %v", err)
	}
}

func TestOSRunner_StdinEmpty(t *testing.T) {
	res, err := execx.OSRunner{}.Run(context.Background(), execx.Cmd{Path: "cat", Timeout: time.Second})
	if err != nil || res.Stdout != "" {
		t.Fatalf("got %+v %v", res, err)
	}
}

func TestOSRunner_StdinPassed(t *testing.T) {
	res, err := execx.OSRunner{}.Run(context.Background(), execx.Cmd{Path: "cat", Stdin: "x"})
	if err != nil || res.Stdout != "x" {
		t.Fatalf("got %+v %v", res, err)
	}
}

func TestOSRunner_EnvAndDir(t *testing.T) {
	dir := t.TempDir()
	res, err := execx.OSRunner{}.Run(context.Background(), execx.Cmd{
		Path: "sh", Args: []string{"-c", "echo $ARTIO_X; pwd -P"}, Env: []string{"ARTIO_X=1"}, Dir: dir,
	})
	if err != nil || !strings.HasPrefix(res.Stdout, "1\n") {
		t.Fatalf("got %+v %v", res, err)
	}
}
