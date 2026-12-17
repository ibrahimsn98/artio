package pi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

func assertGolden(t *testing.T, got, golden string) {
	t.Helper()
	want := readFile(t, filepath.Join("testdata", golden))
	if got != want {
		t.Fatalf("file differs from testdata/%s\ngot:\n%s\nwant:\n%s", golden, got, want)
	}
}

// rawAt decodes the value at the pointer tokens of the JSON file p; nil
// when absent.
func rawAt(t *testing.T, p string, toks ...string) any {
	t.Helper()
	d, err := jsonedit.Parse([]byte(readFile(t, p)))
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if _, err := d.Get(jsonedit.Pointer(toks...), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func mcpFile(home string) string { return filepath.Join(agentDir(home), "mcp.json") }

// Packages change through the pi CLI: install, remove and update, each with
// the source as its one argument and nothing else (no --local, no -y, no
// "--").
func TestPi_MutationArgv(t *testing.T) {
	a, _, run := newTestAdapter(t)
	bin := a.binary()
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		do   func(string) (domain.OpResult, error)
		args []string
	}{
		{"install", func(s string) (domain.OpResult, error) { return a.Plugins().Install(ctx, s) }, []string{"install", "npm:@foo/pi-tools@1.0.0"}},
		{"remove", func(s string) (domain.OpResult, error) { return a.Plugins().Uninstall(ctx, s) }, []string{"remove", "npm:@foo/pi-tools@1.0.0"}},
		{"update", func(s string) (domain.OpResult, error) { return a.Plugins().Update(ctx, s) }, []string{"update", "npm:@foo/pi-tools@1.0.0"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := len(run.CallLog())
			res, err := tt.do("npm:@foo/pi-tools@1.0.0")
			if err != nil {
				t.Fatal(err)
			}
			calls := run.CallLog()[before:]
			if len(calls) != 1 || calls[0].Path != bin || !slices.Equal(calls[0].Args, tt.args) {
				t.Fatalf("calls = %+v, want %s %q", calls, bin, tt.args)
			}
			if want := [][]string{append([]string{bin}, tt.args...)}; !reflect.DeepEqual(res.Commands, want) {
				t.Fatalf("Commands = %q, want %q", res.Commands, want)
			}
		})
	}
	if calls := run.CallLog(); len(calls) != 3 {
		t.Fatalf("calls = %+v", calls)
	}
	// Local paths and git sources go through unchanged.
	for _, s := range []string{"./pi-tools", "git:github.com/u/r@v1", "https://github.com/u/r"} {
		if _, err := a.Plugins().Install(ctx, s); err != nil {
			t.Fatalf("Install(%q) = %v", s, err)
		}
	}
}

// `pi update` with no target updates Pi itself, so an empty source must
// never reach the CLI; neither may anything the parser could take as an
// option or split.
func TestPi_PackageSourceRejected(t *testing.T) {
	a, _, run := newTestAdapter(t)
	ctx := context.Background()
	for _, src := range []string{"", "-l", "--all", "--self", "-y", "a b", " ", "a\tb", "a\nb", "a\x00b", "\xff"} {
		for name, do := range map[string]func(string) (domain.OpResult, error){
			"install": func(s string) (domain.OpResult, error) { return a.Plugins().Install(ctx, s) },
			"remove":  func(s string) (domain.OpResult, error) { return a.Plugins().Uninstall(ctx, s) },
			"update":  func(s string) (domain.OpResult, error) { return a.Plugins().Update(ctx, s) },
		} {
			if _, err := do(src); !errors.Is(err, domain.ErrInvalidArgument) {
				t.Errorf("%s(%q) err = %v, want ErrInvalidArgument", name, src, err)
			}
		}
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v for rejected sources", calls)
	}
}

func TestPi_PackageEnableUnsupported(t *testing.T) {
	a, _, run := newTestAdapter(t)
	for _, on := range []bool{true, false} {
		if _, err := a.Plugins().SetEnabled(context.Background(), "npm:bar", on); !errors.Is(err, domain.ErrNotSupported) {
			t.Fatalf("SetEnabled(%t) err = %v", on, err)
		}
	}
	if len(run.CallLog()) != 0 {
		t.Fatal("ran pi")
	}
}

func TestPi_CLIErrors(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "boom"},
		Err:    &execx.ExitError{Cmd: []string{"pi", "install", "x"}, ExitCode: 2, Stderr: "boom"},
	}}
	var ce *domain.CommandError
	if _, err := a.Plugins().Install(context.Background(), "x"); !errors.As(err, &ce) || ce.ExitCode != 2 {
		t.Fatalf("err = %v, want a CommandError", err)
	}
	o := testOptions(t, t.TempDir(), run)
	o.Binary = ""
	if _, err := New(o).Plugins().Install(context.Background(), "x"); !errors.Is(err, domain.ErrBinaryNotFound) {
		t.Fatalf("err = %v, want ErrBinaryNotFound", err)
	}
}

// With a config directory override, the pi CLI runs with
// PI_CODING_AGENT_DIR=<dir> added to a clone of Options.Env; without one,
// the environment is left alone.
func TestPi_ConfigDirOverrideEnv(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "profile")
	run := &execxtest.Fake{}
	o := testOptions(t, t.TempDir(), run)
	o.ConfigDir = cfg
	o.Env = make([]string, 1, 4) // spare capacity: an append must not leak into o.Env
	o.Env[0] = "FOO=bar"
	a := New(o)
	if _, err := a.Plugins().Install(context.Background(), "npm:bar"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MCP().Remove(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	for _, c := range run.CallLog() {
		if want := []string{"FOO=bar", "PI_CODING_AGENT_DIR=" + cfg}; !slices.Equal(c.Env, want) {
			t.Fatalf("Env = %q, want %q", c.Env, want)
		}
	}
	if len(o.Env) != 1 || o.Env[0] != "FOO=bar" || o.Env[:2][1] != "" {
		t.Fatalf("Options.Env was changed: %q", o.Env[:2])
	}

	// The environment variable alone does not touch the CLI's environment.
	run2 := &execxtest.Fake{}
	o2 := testOptions(t, t.TempDir(), run2)
	o2.Getenv = func(k string) string {
		if k == "PI_CODING_AGENT_DIR" {
			return cfg
		}
		return ""
	}
	if _, err := New(o2).Plugins().Install(context.Background(), "npm:bar"); err != nil {
		t.Fatal(err)
	}
	if c := run2.CallLog()[0]; len(c.Env) != 0 {
		t.Fatalf("Env = %q, want none", c.Env)
	}
}

func TestPi_SkillDeleteAndUpdate(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	if _, err := a.Skills().Delete(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(agentDir(home), "skills", "p1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("p1 still there: %v", err)
	}
	if _, err := a.Skills().Delete(ctx, "p1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := a.Skills().Delete(ctx, "../x"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
	// The shared skill is a symlink: deleting it removes only the link.
	if _, err := a.Skills().Delete(ctx, "shared1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "shared1", "SKILL.md")); err != nil {
		t.Fatalf("the shared skill itself was removed: %v", err)
	}

	home2 := copyHome(t)
	run2 := &execxtest.Fake{}
	o2 := testOptions(t, home2, run2)
	o2.LookPath = func(name string) (string, error) {
		if name == "npx" {
			return "/fake/bin/npx", nil
		}
		return "", errNotOnPath
	}
	b := New(o2)
	if _, err := b.Skills().Update(ctx, "p1"); !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("user skill update err = %v", err)
	}
	if _, err := b.Skills().Update(ctx, "shared1"); err != nil {
		t.Fatal(err)
	}
	calls := run2.CallLog()
	if len(calls) != 1 || !slices.Equal(calls[0].Args[len(calls[0].Args)-5:], []string{"--yes", "skills@1", "update", "-g", "shared1"}) {
		t.Fatalf("calls = %+v", calls)
	}
}

func newStdio(name string) domain.MCPServer {
	return domain.MCPServer{
		Name: name, Transport: domain.TransportStdio, Command: "npx", Args: []string{"-y", "new-server"},
		Env: map[string]string{"NEW_TOKEN": "s3cret-value"},
	}
}

func newStreamable(name string) domain.MCPServer {
	return domain.MCPServer{
		Name: name, Transport: domain.TransportHTTP, URL: "https://new.example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer s3cret-header"},
		Extra:   map[string]any{"type": "streamable-http", "timeout": 30},
		Enabled: ptr(false),
	}
}

// Adding appends to mcpServers and leaves $schema, key order, every other
// server and unrelated top-level keys untouched. Pi's type tokens are
// written: stdio, and streamable-http for an HTTP server that had it.
func TestPi_MCPAddGolden(t *testing.T) {
	a, home, run := newTestAdapter(t)
	ctx := context.Background()
	res, err := a.MCP().Add(ctx, newStdio("added"))
	if err != nil {
		t.Fatal(err)
	}
	if res.File != mcpFile(home) || !res.RestartHint || len(res.Commands) != 0 {
		t.Fatalf("res = %+v", res)
	}
	if _, err := a.MCP().Add(ctx, newStreamable("added/http")); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, readFile(t, mcpFile(home)), "mcp_add.golden")
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v; adds are file edits, never `pi mcp add` (its --env puts secrets in argv)", calls)
	}
	// And they read back as they were given.
	got, err := a.MCP().Get(ctx, "added/http")
	if err != nil || !reflect.DeepEqual(got.Extra, map[string]any{"type": "streamable-http", "timeout": float64(30)}) || got.Enabled == nil || *got.Enabled {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestPi_MCPAddCreatesFile(t *testing.T) {
	home := t.TempDir()
	run := &execxtest.Fake{}
	a := New(testOptions(t, home, run))
	if _, err := a.MCP().Add(context.Background(), newStdio("first")); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "first", "command"); v != "npx" {
		t.Fatalf("command = %v", v)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "first", "type"); v != "stdio" {
		t.Fatalf("type = %v", v)
	}
}

func TestPi_MCPAddRejects(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	before := readFile(t, mcpFile(home))
	sse := domain.MCPServer{Name: "s", Transport: domain.TransportSSE, URL: "https://x/sse"}
	ws := domain.MCPServer{Name: "w", Transport: domain.TransportWS, URL: "wss://x"}
	for _, s := range []domain.MCPServer{sse, ws} {
		if _, err := a.MCP().Add(ctx, s); !errors.Is(err, domain.ErrNotSupported) {
			t.Errorf("Add(%s) err = %v, want ErrNotSupported", s.Transport, err)
		}
		if _, err := a.MCP().Update(ctx, s); !errors.Is(err, domain.ErrNotSupported) {
			t.Errorf("Update(%s) err = %v, want ErrNotSupported", s.Transport, err)
		}
	}
	masked := newStdio("m")
	masked.Env["NEW_TOKEN"] = domain.SecretMask
	if _, err := a.MCP().Add(ctx, masked); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Errorf("masked Add err = %v", err)
	}
	if _, err := a.MCP().Update(ctx, domain.MCPServer{Name: "local", Transport: domain.TransportStdio, Command: "x", Env: map[string]string{"K": domain.SecretMask}}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Errorf("masked Update err = %v", err)
	}
	if _, err := a.MCP().Add(ctx, newStdio("local")); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("duplicate Add err = %v", err)
	}
	if _, err := a.MCP().Update(ctx, newStdio("ghost")); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update missing err = %v", err)
	}
	if after := readFile(t, mcpFile(home)); after != before {
		t.Fatalf("a rejected change wrote the file:\n%s", after)
	}
	// A missing file is not created by an edit.
	b := New(testOptions(t, t.TempDir(), nil))
	if _, err := b.MCP().Update(ctx, newStdio("x")); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Update without a file err = %v", err)
	}
	var pe *fsx.ParseError
	writeFile(t, mcpFile(home), "{ broken")
	if _, err := a.MCP().Add(ctx, newStdio("n")); !errors.As(err, &pe) {
		t.Errorf("broken file err = %v", err)
	}
}

// Writing back what was read changes no byte, for every server shape the
// fixture has (stdio, http, streamable-http, disabled, cwd and timeout).
func TestPi_MCPUpdateUnchangedIsByteIdentical(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	before := readFile(t, mcpFile(home))
	servers, err := a.MCP().List(context.Background())
	if err != nil || len(servers) != 5 {
		t.Fatalf("servers = %+v, %v", servers, err)
	}
	for _, s := range servers {
		if _, err := a.MCP().Update(context.Background(), s); err != nil {
			t.Fatalf("Update(%s): %v", s.Name, err)
		}
	}
	if after := readFile(t, mcpFile(home)); after != before {
		t.Fatalf("file changed:\n%s", after)
	}
}

// An edit replaces the server: Extra is exactly the incoming one (timeout is
// dropped, cwd changed, a new key added), members with equal values keep
// their place, and the rest of the file is untouched.
func TestPi_MCPUpdateReplacesExtra(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	s, err := a.MCP().Get(ctx, "tuned")
	if err != nil {
		t.Fatal(err)
	}
	s.Args = []string{"--flag"}
	s.Extra = map[string]any{"cwd": "/other/dir", "auth": "bearer"}
	if _, err := a.MCP().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, readFile(t, mcpFile(home)), "mcp_edit.golden")
	got, err := a.MCP().Get(ctx, "tuned")
	if err != nil || !reflect.DeepEqual(got.Extra, s.Extra) || !slices.Equal(got.Args, s.Args) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// streamable-http survives an edit that keeps the transport, and goes with
// the transport when it changes. A server stored without a type gets none
// from an edit that keeps its transport.
func TestPi_MCPUpdateStreamableHTTP(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	s, err := a.MCP().Get(ctx, "stream")
	if err != nil {
		t.Fatal(err)
	}
	s.URL = "https://stream.example.com/v2"
	if _, err := a.MCP().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "stream", "type"); v != "streamable-http" {
		t.Fatalf("type = %v", v)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "stream", "url"); v != "https://stream.example.com/v2" {
		t.Fatalf("url = %v", v)
	}

	// Plain http by dropping the marker.
	s.Extra = nil
	if _, err := a.MCP().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "stream", "type"); v != "http" {
		t.Fatalf("type = %v", v)
	}

	// To stdio: the url and the streamable marker are gone.
	to := domain.MCPServer{Name: "stream", Transport: domain.TransportStdio, Command: "srv", Extra: map[string]any{"type": "streamable-http"}}
	if _, err := a.MCP().Update(ctx, to); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "stream"); !reflect.DeepEqual(v, map[string]any{"type": "stdio", "command": "srv"}) {
		t.Fatalf("server = %v", v)
	}

	// "off" has no type: an edit keeps it that way, and keeps enabled.
	off, err := a.MCP().Get(ctx, "off")
	if err != nil {
		t.Fatal(err)
	}
	off.Args = []string{"x"}
	off.Enabled = nil
	if _, err := a.MCP().Update(ctx, off); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "off"); !reflect.DeepEqual(v, map[string]any{"command": "off-server", "args": []any{"x"}, "enabled": false}) {
		t.Fatalf("off = %v", v)
	}
}

// Enabling and disabling write the "enabled" key and never remove the
// server.
func TestPi_MCPSetEnabled(t *testing.T) {
	a, home, run := newTestAdapter(t)
	ctx := context.Background()
	if _, err := a.MCP().SetEnabled(ctx, "local", false); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, readFile(t, mcpFile(home)), "mcp_disable.golden")
	if _, err := a.MCP().SetEnabled(ctx, "off", true); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, mcpFile(home), "mcpServers", "off", "enabled"); v != true {
		t.Fatalf("off.enabled = %v", v)
	}
	got, err := a.MCP().List(ctx)
	if err != nil || len(got) != 5 {
		t.Fatalf("got %d servers, %v", len(got), err)
	}
	if _, err := a.MCP().SetEnabled(ctx, "ghost", true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := a.MCP().SetEnabled(ctx, "", true); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
	if len(run.CallLog()) != 0 {
		t.Fatal("enable and disable are file edits")
	}
}

// Server names holding "/" or "~" are addressed with escaped pointers.
func TestPi_MCPNameWithSlash(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	for _, name := range []string{"org/server", "a~b"} {
		if _, err := a.MCP().Add(ctx, newStdio(name)); err != nil {
			t.Fatal(err)
		}
		if _, err := a.MCP().SetEnabled(ctx, name, false); err != nil {
			t.Fatal(err)
		}
		if v := rawAt(t, mcpFile(home), "mcpServers", name, "enabled"); v != false {
			t.Fatalf("%s enabled = %v", name, v)
		}
		s := newStdio(name)
		s.Command = "changed"
		if _, err := a.MCP().Update(ctx, s); err != nil {
			t.Fatal(err)
		}
		if v := rawAt(t, mcpFile(home), "mcpServers", name, "command"); v != "changed" {
			t.Fatalf("%s command = %v", name, v)
		}
	}
}

// Removing runs `pi mcp remove <name>`; nothing secret is in argv, and what
// the CLI echoes is masked in the result and in the error.
func TestPi_MCPRemove(t *testing.T) {
	a, home, run := newTestAdapter(t)
	bin := a.binary()
	ctx := context.Background()
	run.Responses = []execxtest.FakeResponse{{Result: execx.Result{Stdout: "removed local (API_TOKEN=tok-secret-1)\n"}}}
	res, err := a.MCP().Remove(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	calls := run.CallLog()
	if len(calls) != 1 || calls[0].Path != bin || !slices.Equal(calls[0].Args, []string{"mcp", "remove", "local"}) || calls[0].Stdin != "" {
		t.Fatalf("calls = %+v", calls)
	}
	if want := [][]string{{bin, "mcp", "remove", "local"}}; !reflect.DeepEqual(res.Commands, want) {
		t.Fatalf("Commands = %q", res.Commands)
	}
	if strings.Contains(res.Output, "tok-secret-1") || !strings.Contains(res.Output, domain.SecretMask) {
		t.Fatalf("Output = %q", res.Output)
	}
	if after := readFile(t, mcpFile(home)); !strings.Contains(after, "tok-secret-1") {
		t.Fatal("remove edited the file; the CLI does that")
	}

	// A failure echoing a header secret.
	run.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "bad Authorization: Bearer hdr-secret-2"},
		Err:    &execx.ExitError{Cmd: []string{"pi", "mcp", "remove", "remote"}, ExitCode: 1, Stderr: "bad Authorization: Bearer hdr-secret-2"},
	}}
	res, err = a.MCP().Remove(ctx, "remote")
	var ce *domain.CommandError
	if !errors.As(err, &ce) || strings.Contains(ce.Stderr, "hdr-secret-2") || strings.Contains(res.Output, "hdr-secret-2") {
		t.Fatalf("err = %v, output = %q", err, res.Output)
	}
	if strings.Contains(err.Error(), "hdr-secret-2") {
		t.Fatalf("error text leaks: %v", err)
	}
}

func TestPi_MCPRemoveRejectsNames(t *testing.T) {
	a, _, run := newTestAdapter(t)
	for _, n := range []string{"", "-l", "--local", "a b", "a\nb", "\xff"} {
		if _, err := a.MCP().Remove(context.Background(), n); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Errorf("Remove(%q) err = %v", n, err)
		}
	}
	if len(run.CallLog()) != 0 {
		t.Fatal("ran pi for a rejected name")
	}
}

// Secrets in auth and oauth blocks are masked too.
func TestPi_MCPRemoveMasksAuthBlocks(t *testing.T) {
	a, home, run := newTestAdapter(t)
	writeFile(t, mcpFile(home), `{"mcpServers":{"o":{"url":"https://x","oauth":{"clientSecret":"cs-123"},"auth":"bearer-456"}}}`)
	run.Responses = []execxtest.FakeResponse{{Result: execx.Result{Stdout: "cs-123 bearer-456"}}}
	res, err := a.MCP().Remove(context.Background(), "o")
	if err != nil || strings.Contains(res.Output, "cs-123") || strings.Contains(res.Output, "456") {
		t.Fatalf("res = %+v, %v", res, err)
	}
}
