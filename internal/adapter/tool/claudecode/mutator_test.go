package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

// cmdFailure is a canned non-zero exit of the claude CLI.
func cmdFailure(stdout, stderr string) execxtest.FakeResponse {
	return execxtest.FakeResponse{
		Result: execx.Result{Stdout: stdout, Stderr: stderr, ExitCode: 1},
		Err:    &execx.ExitError{Cmd: []string{"claude"}, ExitCode: 1, Stderr: stderr},
	}
}

// decodeJSON decodes a JSON object for comparisons that ignore key order.
func decodeJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return m
}

// fsOriginalJSON is the fixture's "fs" server as Claude Code expects it back.
const fsOriginalJSON = `{
  "type": "stdio", "command": "npx",
  "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"],
  "env": {"API_KEY": "fixture-key"}, "alwaysLoad": true, "timeout": 600000
}`

// fsEdited is an edit of the fixture's "fs" server with a new secret.
func fsEdited() domain.MCPServer {
	return domain.MCPServer{
		Name: "fs", Transport: domain.TransportStdio, Command: "npx",
		Args:  []string{"-y", "@modelcontextprotocol/server-filesystem", "/srv"},
		Env:   map[string]string{"API_KEY": "rotated-key"},
		Extra: map[string]any{"alwaysLoad": true},
	}
}

func TestClaude_MutationArgv(t *testing.T) {
	type call struct {
		args  []string
		stdin string // compared as JSON when set
	}
	tests := []struct {
		name string
		run  func(a *Adapter) (domain.OpResult, error)
		want []call
	}{
		{"marketplace add github", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(context.Background(), domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"})
		}, []call{{args: []string{"plugin", "marketplace", "add", "--scope", "user", "--", "owner/repo"}}}},
		{"marketplace add local path with a space", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(context.Background(), domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/My Plugins"})
		}, []call{{args: []string{"plugin", "marketplace", "add", "--scope", "user", "--", "/srv/My Plugins"}}}},
		{"marketplace remove", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Remove(context.Background(), "m1")
		}, []call{{args: []string{"plugin", "marketplace", "remove", "--scope", "user", "--", "m1"}}}},
		{"marketplace update", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Update(context.Background(), "m1")
		}, []call{{args: []string{"plugin", "marketplace", "update", "--", "m1"}}}},
		{"plugin install", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Install(context.Background(), "p5@m1")
		}, []call{{args: []string{"plugin", "install", "--scope", "user", "--", "p5@m1"}}}},
		{"plugin uninstall", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Uninstall(context.Background(), "p1@m1")
		}, []call{{args: []string{"plugin", "uninstall", "--scope", "user", "--", "p1@m1"}}}},
		{"plugin enable", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().SetEnabled(context.Background(), "p2@m1", true)
		}, []call{{args: []string{"plugin", "enable", "--scope", "user", "--", "p2@m1"}}}},
		{"plugin disable", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().SetEnabled(context.Background(), "p1@m1", false)
		}, []call{{args: []string{"plugin", "disable", "--scope", "user", "--", "p1@m1"}}}},
		{"plugin update", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Update(context.Background(), "p1@m1")
		}, []call{
			{args: []string{"plugin", "marketplace", "update", "--", "m1"}},
			{args: []string{"plugin", "update", "--scope", "user", "--", "p1@m1"}},
		}},
		// No marketplace to refresh: claude finds the plugin by its name.
		{"plugin update by bare name", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Update(context.Background(), "p1")
		}, []call{{args: []string{"plugin", "update", "--scope", "user", "--", "p1"}}}},
		{"mcp add", func(a *Adapter) (domain.OpResult, error) {
			return a.MCP().Add(context.Background(), domain.MCPServer{
				Name: "web", Transport: domain.TransportHTTP, URL: "https://mcp.example.com/web",
			})
		}, []call{{
			args:  []string{"mcp", "add-json", "--scope", "user", "--", "web", "-"},
			stdin: `{"type": "http", "url": "https://mcp.example.com/web"}`,
		}}},
		{"mcp edit", func(a *Adapter) (domain.OpResult, error) {
			return a.MCP().Update(context.Background(), fsEdited())
		}, []call{
			{args: []string{"mcp", "remove", "--scope", "user", "--", "fs"}},
			{
				args: []string{"mcp", "add-json", "--scope", "user", "--", "fs", "-"},
				stdin: `{"type": "stdio", "command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/srv"],
				         "env": {"API_KEY": "rotated-key"}, "alwaysLoad": true}`,
			},
		}},
		{"mcp remove", func(a *Adapter) (domain.OpResult, error) {
			return a.MCP().Remove(context.Background(), "docs")
		}, []call{{args: []string{"mcp", "remove", "--scope", "user", "--", "docs"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			res, err := tt.run(a)
			if err != nil {
				t.Fatal(err)
			}
			calls := run.CallLog()
			if len(calls) != len(tt.want) {
				t.Fatalf("calls = %+v, want %d", calls, len(tt.want))
			}
			for i, c := range calls {
				w := tt.want[i]
				if c.Path != a.o.Binary || !slices.Equal(c.Args, w.args) {
					t.Errorf("call %d = %s %q, want %s %q", i, c.Path, c.Args, a.o.Binary, w.args)
				}
				if len(c.Env) != 0 {
					t.Errorf("call %d env = %q, want none without a config dir override", i, c.Env)
				}
				switch {
				case w.stdin == "" && c.Stdin != "":
					t.Errorf("call %d stdin = %q, want empty", i, c.Stdin)
				case w.stdin != "" && !reflect.DeepEqual(decodeJSON(t, c.Stdin), decodeJSON(t, w.stdin)):
					t.Errorf("call %d stdin = %s, want %s", i, c.Stdin, w.stdin)
				}
				if i >= len(res.Commands) || !slices.Equal(res.Commands[i], append([]string{c.Path}, c.Args...)) {
					t.Errorf("Commands = %q, want call %d recorded", res.Commands, i)
				}
			}
			if len(res.Commands) != len(calls) {
				t.Errorf("Commands = %q, want one per call", res.Commands)
			}
		})
	}
}

func TestClaude_MutationUnderOverrideCarriesConfigDir(t *testing.T) {
	home := copyHome(t)
	profile := filepath.Join(t.TempDir(), "profile")
	writeFile(t, filepath.Join(profile, ".claude.json"),
		`{"mcpServers": {"alt": {"command": "alt-server", "env": {"ALT_KEY": "alt-secret"}}}}`)
	run := &execxtest.Fake{}
	o := testOptions(t, home, run)
	o.ConfigDir = profile
	a := New(o)
	ctx := context.Background()

	// MCP servers are read from the overridden profile, not ~/.claude.json.
	servers, err := a.MCP().List(ctx)
	if err != nil || !reflect.DeepEqual(mcpNames(servers), []string{"alt"}) {
		t.Fatalf("servers = %v, %v, want the profile's", mcpNames(servers), err)
	}
	if _, err := a.Plugins().SetEnabled(ctx, "p1@m1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MCP().Add(ctx, domain.MCPServer{
		Name: "gh", Transport: domain.TransportStdio, Command: "gh-mcp", Env: map[string]string{"TOKEN": "s3cret"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MCP().Update(ctx, domain.MCPServer{
		Name: "alt", Transport: domain.TransportStdio, Command: "alt-server", Env: map[string]string{"ALT_KEY": "alt-rotated"},
	}); err != nil {
		t.Fatal(err)
	}

	calls := run.CallLog()
	if len(calls) != 4 {
		t.Fatalf("calls = %+v, want disable, add, remove, add", calls)
	}
	wantEnv := []string{"CLAUDE_CONFIG_DIR=" + profile}
	for i, c := range calls {
		if !slices.Equal(c.Env, wantEnv) {
			t.Errorf("call %d (%q) env = %q, want %q", i, c.Args, c.Env, wantEnv)
		}
		for _, secret := range []string{"s3cret", "alt-secret", "alt-rotated"} {
			assertNoSecret(t, secret, "env", c.Env...)
		}
	}
}

func TestClaude_SkillUpdate_SharedRunsSkillsCLI(t *testing.T) {
	a, home, run := newTestAdapter(t)
	res, err := a.Skills().Update(context.Background(), "s2")
	if err != nil {
		t.Fatal(err)
	}
	calls := run.CallLog()
	want := []string{"--yes", "skills@1", "update", "-g", "s2"}
	if len(calls) != 1 || calls[0].Path != "/fake/bin/npx" || !slices.Equal(calls[0].Args, want) || calls[0].Dir != home {
		t.Fatalf("calls = %+v, want npx %q in %s", calls, want, home)
	}
	if len(res.Commands) != 1 || res.Commands[0][0] != "/fake/bin/npx" {
		t.Fatalf("Commands = %q", res.Commands)
	}
}

func TestClaude_SkillUpdate_PluginAndUserSkills(t *testing.T) {
	a, _, run := newTestAdapter(t)
	_, err := a.Skills().Update(context.Background(), "ps")
	if !errors.Is(err, domain.ErrReadOnly) || !strings.Contains(err.Error(), "update plugin p1@m1") {
		t.Fatalf("plugin skill err = %v, want ErrReadOnly pointing at the plugin", err)
	}
	if _, err := a.Skills().Update(context.Background(), "s1"); !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("user skill err = %v, want ErrNotSupported", err)
	}
	if _, err := a.Skills().Update(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing skill err = %v, want ErrNotFound", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("calls = %+v, want none", calls)
	}
}

// A marketplace that cannot be refreshed fails the update: `claude plugin
// update` would only warn, keep the installed version and exit 0.
func TestClaude_PluginUpdate_FailedRefreshStops(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{cmdFailure("Updating marketplace: m1...\n", "repository not found\n")}
	res, err := a.Plugins().Update(context.Background(), "p1@m1")
	var ce *domain.CommandError
	if !errors.As(err, &ce) || ce.Stderr != "repository not found\n" {
		t.Fatalf("err = %v, want the refresh's failure", err)
	}
	if calls := run.CallLog(); len(calls) != 1 {
		t.Fatalf("calls = %+v, want only the refresh", calls)
	}
	if want := [][]string{{a.o.Binary, "plugin", "marketplace", "update", "--", "m1"}}; !reflect.DeepEqual(res.Commands, want) {
		t.Fatalf("Commands = %q, want %q", res.Commands, want)
	}
}

// The result of an update carries the output of both commands, also when
// the second one fails.
func TestClaude_PluginUpdate_KeepsBothOutputs(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{
		{Result: execx.Result{Stdout: "refreshed\n"}},
		cmdFailure("", "needs a confirmation\n"),
	}
	res, err := a.Plugins().Update(context.Background(), "p1@m1")
	if !errors.Is(err, domain.ErrCommandFailed) || res.Output != "refreshed\nneeds a confirmation\n" || len(res.Commands) != 2 {
		t.Fatalf("res = %+v, err = %v; want the update's failure with both outputs", res, err)
	}
}

func TestClaude_MutationRejectsBadArgs(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		run  func(a *Adapter) error
		want error
	}{
		{"marketplace update without a name updates all", func(a *Adapter) error {
			_, err := a.Marketplaces().Update(ctx, "")
			return err
		}, domain.ErrInvalidArgument},
		{"marketplace remove empty", func(a *Adapter) error {
			_, err := a.Marketplaces().Remove(ctx, "")
			return err
		}, domain.ErrInvalidArgument},
		{"marketplace remove option-like", func(a *Adapter) error {
			_, err := a.Marketplaces().Remove(ctx, "--all")
			return err
		}, domain.ErrInvalidArgument},
		{"marketplace add bad github source", func(a *Adapter) error {
			_, err := a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "-owner/repo"})
			return err
		}, domain.ErrInvalidArgument},
		{"marketplace add relative path", func(a *Adapter) error {
			_, err := a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "plugins"})
			return err
		}, domain.ErrInvalidArgument},
		{"marketplace add with an option-like ref", func(a *Adapter) error {
			_, err := a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: "--all"})
			return err
		}, domain.ErrInvalidArgument},
		{"plugin install empty", func(a *Adapter) error {
			_, err := a.Plugins().Install(ctx, "")
			return err
		}, domain.ErrInvalidArgument},
		{"plugin install option-like", func(a *Adapter) error {
			_, err := a.Plugins().Install(ctx, "-y")
			return err
		}, domain.ErrInvalidArgument},
		{"plugin install with a space", func(a *Adapter) error {
			_, err := a.Plugins().Install(ctx, "p1 @m1")
			return err
		}, domain.ErrInvalidArgument},
		{"plugin enable with a newline", func(a *Adapter) error {
			_, err := a.Plugins().SetEnabled(ctx, "p1@m1\n", true)
			return err
		}, domain.ErrInvalidArgument},
		{"plugin update with a control char", func(a *Adapter) error {
			_, err := a.Plugins().Update(ctx, "p1\x00@m1")
			return err
		}, domain.ErrInvalidArgument},
		{"plugin update with an option-like marketplace", func(a *Adapter) error {
			_, err := a.Plugins().Update(ctx, "p1@--all")
			return err
		}, domain.ErrInvalidArgument},
		{"plugin uninstall with a tab", func(a *Adapter) error {
			_, err := a.Plugins().Uninstall(ctx, "p1\t@m1")
			return err
		}, domain.ErrInvalidArgument},
		{"mcp remove empty", func(a *Adapter) error {
			_, err := a.MCP().Remove(ctx, "")
			return err
		}, domain.ErrInvalidArgument},
		{"mcp add option-like name", func(a *Adapter) error {
			_, err := a.MCP().Add(ctx, domain.MCPServer{Name: "-s", Transport: domain.TransportStdio, Command: "x"})
			return err
		}, domain.ErrInvalidArgument},
		{"mcp add invalid server", func(a *Adapter) error {
			_, err := a.MCP().Add(ctx, domain.MCPServer{Name: "x", Transport: domain.TransportStdio})
			return err
		}, domain.ErrInvalidArgument},
		{"mcp add masked secret", func(a *Adapter) error {
			_, err := a.MCP().Add(ctx, domain.MCPServer{
				Name: "x", Transport: domain.TransportStdio, Command: "x", Env: map[string]string{"K": domain.SecretMask},
			})
			return err
		}, domain.ErrInvalidArgument},
		{"mcp edit masked secret", func(a *Adapter) error {
			s := fsEdited()
			s.Env["API_KEY"] = domain.SecretMask
			_, err := a.MCP().Update(ctx, s)
			return err
		}, domain.ErrInvalidArgument},
		{"mcp edit unknown server", func(a *Adapter) error {
			s := fsEdited()
			s.Name = "ghost"
			_, err := a.MCP().Update(ctx, s)
			return err
		}, domain.ErrNotFound},
		{"mcp set enabled", func(a *Adapter) error {
			_, err := a.MCP().SetEnabled(ctx, "fs", false)
			return err
		}, domain.ErrNotSupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			if err := tt.run(a); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if calls := run.CallLog(); len(calls) != 0 {
				t.Fatalf("calls = %+v, want none", calls)
			}
		})
	}
}

func TestClaude_Mutation_NoBinary(t *testing.T) {
	home := copyHome(t)
	run := &execxtest.Fake{}
	o := testOptions(t, home, run)
	o.Binary = ""
	_, err := New(o).Plugins().Install(context.Background(), "p5@m1")
	if !errors.Is(err, domain.ErrBinaryNotFound) {
		t.Fatalf("err = %v, want ErrBinaryNotFound", err)
	}
	if len(run.CallLog()) != 0 {
		t.Fatal("ran a command without a binary")
	}
}

// assertNoSecret fails when any of texts contains secret.
func assertNoSecret(t *testing.T, secret string, what string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if strings.Contains(s, secret) {
			t.Errorf("%s contains the secret %q: %q", what, secret, s)
		}
	}
}

func commandsText(res domain.OpResult) string {
	var parts []string
	for _, c := range res.Commands {
		parts = append(parts, strings.Join(c, " "))
	}
	return strings.Join(parts, "\n")
}

func TestClaude_MCPAdd_SecretsOnStdinNotArgv(t *testing.T) {
	a, _, run := newTestAdapter(t)
	srv := domain.MCPServer{
		Name: "gh", Transport: domain.TransportStdio, Command: "gh-mcp", Args: []string{"--stdio"},
		Env: map[string]string{"TOKEN": "s3cret"},
	}
	res, err := a.MCP().Add(context.Background(), srv)
	if err != nil {
		t.Fatal(err)
	}
	calls := run.CallLog()
	if len(calls) != 1 {
		t.Fatalf("calls = %+v", calls)
	}
	assertNoSecret(t, "s3cret", "argv", append([]string{calls[0].Path}, calls[0].Args...)...)
	assertNoSecret(t, "s3cret", "OpResult.Commands", commandsText(res))
	if !strings.Contains(calls[0].Stdin, "s3cret") {
		t.Fatalf("stdin = %q, want the secret there", calls[0].Stdin)
	}
	want := `{"type": "stdio", "command": "gh-mcp", "args": ["--stdio"], "env": {"TOKEN": "s3cret"}}`
	if !reflect.DeepEqual(decodeJSON(t, calls[0].Stdin), decodeJSON(t, want)) {
		t.Fatalf("stdin = %s, want %s", calls[0].Stdin, want)
	}
}

func TestClaude_MCPAdd_FailureRedactsSecrets(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{
		cmdFailure(`parsed {"env":{"TOKEN":"s3cret"}}`, "Invalid config: TOKEN=s3cret is rejected"),
	}
	srv := domain.MCPServer{
		Name: "gh", Transport: domain.TransportHTTP, URL: "https://x.example.com/mcp",
		Headers: map[string]string{"Authorization": "s3cret"},
	}
	res, err := a.MCP().Add(context.Background(), srv)
	if !errors.Is(err, domain.ErrCommandFailed) {
		t.Fatalf("err = %v, want ErrCommandFailed", err)
	}
	var ce *domain.CommandError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v, want a *domain.CommandError", err)
	}
	assertNoSecret(t, "s3cret", "error", err.Error(), ce.Stderr, strings.Join(ce.Cmd, " "))
	assertNoSecret(t, "s3cret", "OpResult", res.Output, commandsText(res))
	if !strings.Contains(ce.Stderr, "Invalid config: TOKEN="+domain.SecretMask) {
		t.Fatalf("stderr = %q, want the secret masked in place", ce.Stderr)
	}
}

func TestClaude_MCPEdit_RollbackOnAddFailure(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{
		{},                                    // remove succeeds
		cmdFailure("", "rotated-key refused"), // add of the edit fails
		{},                                    // the original is re-added
	}
	res, err := a.MCP().Update(context.Background(), fsEdited())
	if !errors.Is(err, domain.ErrCommandFailed) {
		t.Fatalf("err = %v, want the add error (ErrCommandFailed)", err)
	}
	var ce *domain.CommandError
	if !errors.As(err, &ce) || !strings.Contains(ce.Stderr, "refused") {
		t.Fatalf("err = %v, want the add's *domain.CommandError", err)
	}
	calls := run.CallLog()
	if len(calls) != 3 {
		t.Fatalf("calls = %+v, want remove, add, re-add", calls)
	}
	addArgs := []string{"mcp", "add-json", "--scope", "user", "--", "fs", "-"}
	if !slices.Equal(calls[0].Args, []string{"mcp", "remove", "--scope", "user", "--", "fs"}) ||
		!slices.Equal(calls[1].Args, addArgs) || !slices.Equal(calls[2].Args, addArgs) {
		t.Fatalf("calls = %+v", calls)
	}
	if !reflect.DeepEqual(decodeJSON(t, calls[2].Stdin), decodeJSON(t, fsOriginalJSON)) {
		t.Fatalf("re-add stdin = %s, want the original with its unmasked secret %s", calls[2].Stdin, fsOriginalJSON)
	}
	if len(res.Commands) != 3 {
		t.Fatalf("Commands = %q, want all three", res.Commands)
	}
	for _, secret := range []string{"fixture-key", "rotated-key"} {
		assertNoSecret(t, secret, "error", err.Error(), ce.Stderr)
		assertNoSecret(t, secret, "OpResult", res.Output, commandsText(res))
	}
}

func TestClaude_MCPEdit_RollbackFailureKeepsAddError(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{
		{},
		cmdFailure("", "add failed"),
		cmdFailure("", "fixture-key restore failed"),
	}
	_, err := a.MCP().Update(context.Background(), fsEdited())
	var ce *domain.CommandError
	if !errors.As(err, &ce) || !strings.Contains(ce.Stderr, "add failed") {
		t.Fatalf("err = %v, want the add's *domain.CommandError first", err)
	}
	if !strings.Contains(err.Error(), "restore") {
		t.Fatalf("err = %v, want the failed restore mentioned", err)
	}
	assertNoSecret(t, "fixture-key", "error", err.Error())
}

func TestClaude_MCPRemove_FailureRedactsStoredSecrets(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{cmdFailure("", `cannot remove {"headers":{"Authorization":"Bearer fixture-token"}}`)}
	_, err := a.MCP().Remove(context.Background(), "docs")
	if !errors.Is(err, domain.ErrCommandFailed) {
		t.Fatalf("err = %v", err)
	}
	assertNoSecret(t, "fixture-token", "error", err.Error())
}

// cancellingRunner cancels the caller's context while the edit's add runs
// (a disconnect or Ctrl-C), then fails that add. Like exec.CommandContext,
// it refuses to start a command whose context is already done.
type cancellingRunner struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	calls   []execx.Cmd
	started []bool
}

func (r *cancellingRunner) Run(ctx context.Context, c execx.Cmd) (execx.Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
	if err := ctx.Err(); err != nil {
		r.started = append(r.started, false)
		return execx.Result{}, err
	}
	r.started = append(r.started, true)
	if len(r.calls) == 2 {
		r.cancel()
		return execx.Result{}, &execx.ExitError{Cmd: []string{"claude"}, ExitCode: 1, Stderr: "add failed"}
	}
	return execx.Result{}, nil
}

func TestClaude_MCPEdit_RollbackSurvivesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	run := &cancellingRunner{cancel: cancel}
	a := New(testOptions(t, copyHome(t), run))

	_, err := a.MCP().Update(ctx, fsEdited())
	if !errors.Is(err, domain.ErrCommandFailed) || !strings.Contains(err.Error(), "restored") {
		t.Fatalf("err = %v, want the add error with the original restored", err)
	}
	if !slices.Equal(run.started, []bool{true, true, true}) {
		t.Fatalf("started = %v, want remove, add and restore all to start despite the cancellation", run.started)
	}
	if !reflect.DeepEqual(decodeJSON(t, run.calls[2].Stdin), decodeJSON(t, fsOriginalJSON)) {
		t.Fatalf("restore stdin = %s, want the original", run.calls[2].Stdin)
	}
	if run.calls[2].Timeout <= 0 {
		t.Fatal("the restore ran without a timeout")
	}
}

func TestClaude_MCPEdit_AlreadyCancelledChangesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a, _, run := newTestAdapter(t)
	if _, err := a.MCP().Update(ctx, fsEdited()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("calls = %+v, want none", calls)
	}
}

func TestClaude_MCPEdit_RemoveFailureStops(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{cmdFailure("", "no such server")}
	_, err := a.MCP().Update(context.Background(), fsEdited())
	if !errors.Is(err, domain.ErrCommandFailed) {
		t.Fatalf("err = %v", err)
	}
	if calls := run.CallLog(); len(calls) != 1 {
		t.Fatalf("calls = %+v, want only the remove", calls)
	}
}

func TestClaude_SkillDelete_SharedRemovesLinkOnly(t *testing.T) {
	a, home, run := newTestAdapter(t)
	ctx := context.Background()
	link := filepath.Join(home, ".claude", "skills", "s2")
	target := filepath.Join(home, ".agents", "skills", "s2", "SKILL.md")

	res, err := a.Skills().Delete(ctx, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if res.File != link {
		t.Fatalf("File = %q, want %q", res.File, link)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("link still there: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("shared skill was deleted with the link: %v", err)
	}

	if _, err := a.Skills().Delete(ctx, "ps"); !errors.Is(err, domain.ErrReadOnly) {
		t.Fatalf("plugin skill err = %v, want ErrReadOnly", err)
	}
	ps := filepath.Join(home, ".claude", "plugins", "cache", "m1", "p1", "1.0.0", "skills", "ps", "SKILL.md")
	if _, err := os.Stat(ps); err != nil {
		t.Fatalf("plugin skill touched: %v", err)
	}

	if _, err := a.Skills().Delete(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "s1")); !os.IsNotExist(err) {
		t.Fatalf("user skill still there: %v", err)
	}
	if _, err := a.Skills().Delete(ctx, "../etc"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("traversal err = %v, want ErrInvalidArgument", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("calls = %+v, want none (skill delete is a file change)", calls)
	}
}
