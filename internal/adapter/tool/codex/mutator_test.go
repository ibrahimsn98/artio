package codex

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
	"github.com/ibrahimsn98/artio/internal/platform/tomledit"
)

// forbidden are flags artio never passes to codex: -c/--config and
// --enable/--disable override config for one run, --sparse changes how a
// marketplace is cloned, and codex has no --yes.
var forbidden = []string{"-c", "--config", "--enable", "--disable", "--sparse", "--yes", "-y"}

// lineDiff drops the lines a and b share at the start and at the end and
// returns what is left of each: the lines an edit removed and added.
func lineDiff(a, b string) (removed, added []string) {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	p := 0
	for p < len(al) && p < len(bl) && al[p] == bl[p] {
		p++
	}
	s := 0
	for s < len(al)-p && s < len(bl)-p && al[len(al)-1-s] == bl[len(bl)-1-s] {
		s++
	}
	return al[p : len(al)-s], bl[p : len(bl)-s]
}

func wantLines(t *testing.T, before, after string, wantRemoved, wantAdded []string) {
	t.Helper()
	rm, add := lineDiff(before, after)
	if !slices.Equal(rm, wantRemoved) || !slices.Equal(add, wantAdded) {
		t.Fatalf("changed lines\n removed: %q\n added:   %q\nwant\n removed: %q\n added:   %q\nfile:\n%s",
			rm, add, wantRemoved, wantAdded, after)
	}
}

// golden reads testdata/<name>, with homeToken replaced by home.
func golden(t *testing.T, name, home string) string {
	t.Helper()
	return strings.ReplaceAll(readFile(t, filepath.Join("testdata", name)), homeToken, home)
}

// newServer is a stdio server with a secret in its env.
func newServer(name string) domain.MCPServer {
	return domain.MCPServer{
		Name: name, Transport: domain.TransportStdio, Command: "npx",
		Args: []string{"-y", "new-server"},
		Env:  map[string]string{"NEW_TOKEN": "s3cret-value"},
	}
}

// assertNoFileChange checks that config.toml still holds orig and that no
// backup was written.
func assertNoFileChange(t *testing.T, home, orig string) {
	t.Helper()
	if got := readFile(t, configFile(home)); got != orig {
		t.Errorf("config.toml changed:\n%s", got)
	}
	if _, err := os.Stat(configFile(home) + fsx.BackupSuffix); !os.IsNotExist(err) {
		t.Errorf("backup written: %v", err)
	}
}

func TestCodex_MutationArgv(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		run  func(a *Adapter) (domain.OpResult, error)
		want []string
	}{
		{"marketplace add github", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"})
		}, []string{"plugin", "marketplace", "add", "--", "owner/repo"}},
		{"marketplace add git at ref", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/t/p.git", Ref: "release/v1.2"})
		}, []string{"plugin", "marketplace", "add", "--ref=release/v1.2", "--", "https://git.example.com/t/p.git"}},
		{"marketplace add local", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/plugins"})
		}, []string{"plugin", "marketplace", "add", "--", "/srv/plugins"}},
		// argv runs without a shell and "--" guards options, so a local path
		// may hold spaces (R31).
		{"marketplace add local with spaces", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/Users/x/Library/Application Support/mkt"})
		}, []string{"plugin", "marketplace", "add", "--", "/Users/x/Library/Application Support/mkt"}},
		{"marketplace remove", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Remove(ctx, "team")
		}, []string{"plugin", "marketplace", "remove", "--", "team"}},
		{"marketplace update", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Update(ctx, "team")
		}, []string{"plugin", "marketplace", "upgrade", "--", "team"}},
		{"plugin install", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Install(ctx, "fmt@local-mkt")
		}, []string{"plugin", "add", "--", "fmt@local-mkt"}},
		{"plugin uninstall", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Uninstall(ctx, "browser@openai-bundled")
		}, []string{"plugin", "remove", "--", "browser@openai-bundled"}},
		{"mcp remove", func(a *Adapter) (domain.OpResult, error) {
			return a.MCP().Remove(ctx, "node_repl")
		}, []string{"mcp", "remove", "--", "node_repl"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			res, err := tt.run(a)
			if err != nil {
				t.Fatal(err)
			}
			calls := run.CallLog()
			if len(calls) != 1 {
				t.Fatalf("calls = %+v, want one", calls)
			}
			c := calls[0]
			if c.Path != a.o.Binary || !slices.Equal(c.Args, tt.want) || c.Stdin != "" || len(c.Env) != 0 {
				t.Fatalf("call = %+v, want %s %q with no stdin or env", c, a.o.Binary, tt.want)
			}
			if !reflect.DeepEqual(res.Commands, [][]string{append([]string{a.o.Binary}, tt.want...)}) {
				t.Fatalf("Commands = %q", res.Commands)
			}
			for _, bad := range forbidden {
				if slices.Contains(c.Args, bad) {
					t.Errorf("argv has %s", bad)
				}
			}
		})
	}
}

// Each CLI capability's Command is the argv run, with the user's values
// shown as placeholders.
func TestCodex_CapabilityCommandsMatchArgv(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		kind   domain.ResourceKind
		act    domain.Action
		run    func(a *Adapter) error
		values map[string]string // argv element -> placeholder
	}{
		{domain.KindMarketplace, domain.ActAdd, func(a *Adapter) error {
			_, err := a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: "v1"})
			return err
		}, map[string]string{"--ref=v1": "[--ref=<ref>]", "owner/repo": "<source>"}},
		{domain.KindMarketplace, domain.ActRemove, func(a *Adapter) error {
			_, err := a.Marketplaces().Remove(ctx, "team")
			return err
		}, map[string]string{"team": "<name>"}},
		{domain.KindMarketplace, domain.ActUpdate, func(a *Adapter) error {
			_, err := a.Marketplaces().Update(ctx, "team")
			return err
		}, map[string]string{"team": "<name>"}},
		{domain.KindPlugin, domain.ActAdd, func(a *Adapter) error {
			_, err := a.Plugins().Install(ctx, "fmt@local-mkt")
			return err
		}, map[string]string{"fmt@local-mkt": "<id>"}},
		{domain.KindPlugin, domain.ActRemove, func(a *Adapter) error {
			_, err := a.Plugins().Uninstall(ctx, "fmt@local-mkt")
			return err
		}, map[string]string{"fmt@local-mkt": "<id>"}},
		{domain.KindPlugin, domain.ActUpdate, func(a *Adapter) error {
			_, err := a.Plugins().Update(ctx, "deploy@team")
			return err
		}, map[string]string{"deploy@team": "<id>", "team": "<marketplace>"}},
		{domain.KindMCP, domain.ActRemove, func(a *Adapter) error {
			_, err := a.MCP().Remove(ctx, "node_repl")
			return err
		}, map[string]string{"node_repl": "<name>"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind)+" "+string(tt.act), func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			if err := tt.run(a); err != nil {
				t.Fatal(err)
			}
			var cmds []string
			for _, c := range run.CallLog() {
				words := []string{"codex"}
				for _, arg := range c.Args {
					words = append(words, cmpOr(tt.values[arg], arg))
				}
				cmds = append(cmds, strings.Join(words, " "))
			}
			got := a.capabilities().Get(tt.kind, tt.act)
			// The note says when a step runs; it is not part of the argv.
			if want := strings.Join(cmds, " && "); strings.ReplaceAll(got.Command, gitOnlyNote, "") != want || got.Via != domain.ViaCLI {
				t.Fatalf("capability = %+v, want CLI command %q", got, want)
			}
		})
	}

	// From a local marketplace only the step without the note runs.
	t.Run("plugin update from a local marketplace", func(t *testing.T) {
		a, _, run := newTestAdapter(t)
		if _, err := a.Plugins().Update(ctx, "fmt@local-mkt"); err != nil {
			t.Fatal(err)
		}
		tmpl := a.capabilities().Get(domain.KindPlugin, domain.ActUpdate).Command
		upgrade, add, ok := strings.Cut(tmpl, " && ")
		calls := run.CallLog()
		if !ok || !strings.HasSuffix(upgrade, gitOnlyNote) || len(calls) != 1 ||
			"codex "+strings.ReplaceAll(strings.Join(calls[0].Args, " "), "fmt@local-mkt", "<id>") != add {
			t.Fatalf("template %q, calls %+v: want only the step after the noted one", tmpl, calls)
		}
	})
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func TestCodex_CLIRejectsUnsafeValues(t *testing.T) {
	ctx := context.Background()
	ops := map[string]func(a *Adapter, v string) error{
		"marketplace remove": func(a *Adapter, v string) error { _, err := a.Marketplaces().Remove(ctx, v); return err },
		"marketplace update": func(a *Adapter, v string) error { _, err := a.Marketplaces().Update(ctx, v); return err },
		"plugin install":     func(a *Adapter, v string) error { _, err := a.Plugins().Install(ctx, v); return err },
		"plugin uninstall":   func(a *Adapter, v string) error { _, err := a.Plugins().Uninstall(ctx, v); return err },
		"plugin update":      func(a *Adapter, v string) error { _, err := a.Plugins().Update(ctx, v); return err },
		"plugin enable":      func(a *Adapter, v string) error { _, err := a.Plugins().SetEnabled(ctx, v, true); return err },
		"plugin disable":     func(a *Adapter, v string) error { _, err := a.Plugins().SetEnabled(ctx, v, false); return err },
		"mcp remove":         func(a *Adapter, v string) error { _, err := a.MCP().Remove(ctx, v); return err },
		"marketplace add ref": func(a *Adapter, v string) error {
			_, err := a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: v})
			return err
		},
	}
	// An empty name would make `marketplace upgrade` upgrade every git
	// marketplace.
	unsafe := []string{"", "-x", "--all", "a b", "a\tb", "a\nb", "a\x00b", "a\xffb"}
	extra := map[string][]string{
		"plugin install":      {"nomarketplace", "@m", "p@", "p@-m"},
		"plugin uninstall":    {"nomarketplace", "@m", "p@"},
		"plugin update":       {"nomarketplace", "@m", "p@", "p@-m"},
		"plugin enable":       {"nomarketplace", "@m", "p@"},
		"plugin disable":      {"nomarketplace", "@m", "p@"},
		"marketplace add ref": {"a..b", "a:b", "a~1", "a^", "a*", "a?", "a[b", `a\b`, "a+b"},
	}
	for name, op := range ops {
		values := slices.Concat(unsafe, extra[name])
		if name == "marketplace add ref" {
			values = slices.DeleteFunc(values, func(v string) bool { return v == "" }) // no ref means the default branch
		}
		for _, v := range values {
			t.Run(name+" "+strings.NewReplacer("\x00", "NUL", "\xff", "BAD").Replace(v), func(t *testing.T) {
				a, home, run := newTestAdapter(t)
				orig := readFile(t, configFile(home))
				if err := op(a, v); !errors.Is(err, domain.ErrInvalidArgument) {
					t.Fatalf("err = %v, want ErrInvalidArgument", err)
				}
				if calls := run.CallLog(); len(calls) != 0 {
					t.Fatalf("ran %+v", calls)
				}
				assertNoFileChange(t, home, orig)
			})
		}
	}
}

func TestCodex_MarketplaceAddRejectsBadSources(t *testing.T) {
	for _, tt := range []struct {
		name string
		src  domain.MarketplaceSource
	}{
		{"unknown type", domain.MarketplaceSource{Type: "weird", Value: "x"}},
		{"option-like", domain.MarketplaceSource{Type: domain.SourceGit, Value: "--upload-pack=x"}},
		{"bad github", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "nope"}},
		{"relative local", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "rel/path"}},
		// Spaces are allowed in a local path only (R31).
		{"whitespace in git url", domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/a b.git"}},
		{"tab in local path", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/a\tb"}},
		{"newline in local path", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/a\nb"}},
		{"NUL in local path", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/a\x00b"}},
		{"DEL in local path", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/a\x7fb"}},
		{"invalid UTF-8 local path", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/a\xffb"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			if _, err := a.Marketplaces().Add(context.Background(), tt.src); !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("err = %v, want ErrInvalidArgument", err)
			}
			if calls := run.CallLog(); len(calls) != 0 {
				t.Fatalf("ran %+v", calls)
			}
		})
	}
}

func TestCodex_CLIFailureAndMissingBinary(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "boom\n", ExitCode: 1},
		Err:    &execx.ExitError{Cmd: []string{"codex"}, ExitCode: 1, Stderr: "boom\n"},
	}}
	res, err := a.Plugins().Install(context.Background(), "fmt@local-mkt")
	var ce *domain.CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 1 || !strings.Contains(ce.Stderr, "boom") {
		t.Fatalf("err = %v, want a CommandError with stderr", err)
	}
	if len(res.Commands) != 1 {
		t.Fatalf("Commands = %q", res.Commands)
	}

	o := testOptions(t, copyHome(t), &execxtest.Fake{})
	o.Binary = ""
	b := New(o)
	b.known = nil
	if _, err := b.Plugins().Install(context.Background(), "fmt@local-mkt"); !errors.Is(err, domain.ErrBinaryNotFound) {
		t.Fatalf("err = %v, want ErrBinaryNotFound", err)
	}
}

// With a ConfigDir override every codex run, the catalog read included,
// gets CODEX_HOME=<that dir> after the caller's own Env, and file edits land
// in that dir.
func TestCodex_ConfigDirOverride_CLIEnv(t *testing.T) {
	ctx := context.Background()
	home := copyHome(t)
	cfg := filepath.Join(t.TempDir(), "codex-profile")
	writeFile(t, filepath.Join(cfg, "config.toml"), readFile(t, configFile(home)))
	run := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: `{"installed": [], "available": []}`}}}}
	o := testOptions(t, home, run)
	o.ConfigDir = cfg
	o.Env = []string{"FOO=bar"}
	a := New(o)
	if _, err := a.Plugins().Catalog(ctx); err != nil {
		t.Fatal(err)
	}
	ops := map[string]func() error{
		"marketplace add": func() error {
			_, err := a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"})
			return err
		},
		"marketplace remove": func() error { _, err := a.Marketplaces().Remove(ctx, "team"); return err },
		"marketplace update": func() error { _, err := a.Marketplaces().Update(ctx, "team"); return err },
		"plugin install":     func() error { _, err := a.Plugins().Install(ctx, "fmt@local-mkt"); return err },
		"plugin uninstall":   func() error { _, err := a.Plugins().Uninstall(ctx, "fmt@local-mkt"); return err },
		// From a git marketplace: both of its commands run.
		"plugin update": func() error { _, err := a.Plugins().Update(ctx, "deploy@team"); return err },
		"mcp remove":    func() error { _, err := a.MCP().Remove(ctx, "node_repl"); return err },
	}
	for name, op := range ops {
		if err := op(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	calls := run.CallLog()
	if len(calls) != 9 { // the catalog read, six commands and the two of plugin update
		t.Fatalf("calls = %+v, want 9", calls)
	}
	want := []string{"FOO=bar", "CODEX_HOME=" + cfg}
	for i, c := range calls {
		if !slices.Equal(c.Env, want) {
			t.Errorf("call %d (%q) env = %q, want %q", i, c.Args, c.Env, want)
		}
	}
	if !slices.Equal(o.Env, []string{"FOO=bar"}) {
		t.Fatalf("caller's Env = %q", o.Env)
	}

	if _, err := a.Plugins().SetEnabled(ctx, "browser@openai-bundled", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(t, filepath.Join(cfg, "config.toml")), "[plugins.\"browser@openai-bundled\"]\nenabled = false\n") {
		t.Fatal("the override's config.toml was not edited")
	}
	if readFile(t, configFile(home)) != golden(t, filepath.Join("home", ".codex", "config.toml"), home) {
		t.Fatal("~/.codex/config.toml was edited")
	}
}

// A plugin from a git marketplace (or one artio cannot tell is local) is
// updated by upgrading its marketplace, then adding it again.
func TestCodex_PluginUpdate_UpgradesMarketplaceFirst(t *testing.T) {
	for _, tc := range []struct{ id, mkt string }{
		{"deploy@team", "team"},
		{"browser@openai-bundled", "openai-bundled"}, // not configured: codex decides
	} {
		t.Run(tc.id, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			run.Responses = []execxtest.FakeResponse{
				{Result: execx.Result{Stdout: "upgraded " + tc.mkt + "\n"}},
				{Result: execx.Result{Stdout: "added\n"}},
			}
			res, err := a.Plugins().Update(context.Background(), tc.id)
			if err != nil {
				t.Fatal(err)
			}
			want := [][]string{
				{"plugin", "marketplace", "upgrade", "--", tc.mkt},
				{"plugin", "add", "--", tc.id},
			}
			calls := run.CallLog()
			if len(calls) != 2 {
				t.Fatalf("calls = %+v, want two", calls)
			}
			for i, c := range calls {
				if !slices.Equal(c.Args, want[i]) {
					t.Fatalf("call %d = %q, want %q", i, c.Args, want[i])
				}
			}
			wantCmds := [][]string{append([]string{a.o.Binary}, want[0]...), append([]string{a.o.Binary}, want[1]...)}
			if !reflect.DeepEqual(res.Commands, wantCmds) {
				t.Fatalf("Commands = %q, want %q", res.Commands, wantCmds)
			}
			if res.Output != "upgraded "+tc.mkt+"\nadded\n" {
				t.Fatalf("Output = %q", res.Output)
			}
		})
	}

	// A failed upgrade stops there.
	b, _, brun := newTestAdapter(t)
	brun.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "upgrade failed\n", ExitCode: 1},
		Err:    &execx.ExitError{Cmd: []string{"codex"}, ExitCode: 1, Stderr: "upgrade failed\n"},
	}}
	res, err := b.Plugins().Update(context.Background(), "deploy@team")
	if !errors.Is(err, domain.ErrCommandFailed) || len(res.Commands) != 1 || len(brun.CallLog()) != 1 {
		t.Fatalf("res = %+v, err = %v, calls = %+v; want the upgrade's failure and no add", res, err, brun.CallLog())
	}
}

// Codex upgrades only git marketplaces ("Only configured Git marketplaces
// can be upgraded."), and a local one is read in place: a plugin from it is
// only added again.
func TestCodex_PluginUpdate_LocalMarketplaceOnlyAdds(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{{Result: execx.Result{Stdout: "added fmt\n"}}}
	res, err := a.Plugins().Update(context.Background(), "fmt@local-mkt")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"plugin", "add", "--", "fmt@local-mkt"}
	if calls := run.CallLog(); len(calls) != 1 || !slices.Equal(calls[0].Args, want) {
		t.Fatalf("calls = %+v, want only %q", calls, want)
	}
	if wantCmds := [][]string{append([]string{a.o.Binary}, want...)}; !reflect.DeepEqual(res.Commands, wantCmds) {
		t.Fatalf("Commands = %q, want %q", res.Commands, wantCmds)
	}
	if res.Output != "added fmt\n" {
		t.Fatalf("Output = %q", res.Output)
	}
}

// config.toml that cannot be read fails the update before codex runs.
func TestCodex_PluginUpdate_ConfigErrorRunsNothing(t *testing.T) {
	a, home, run := newTestAdapter(t)
	writeFile(t, configFile(home), "[broken\n")
	_, err := a.Plugins().Update(context.Background(), "fmt@local-mkt")
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || len(run.CallLog()) != 0 {
		t.Fatalf("err = %v, calls = %+v; want a ParseError and no codex run", err, run.CallLog())
	}
}

// A plugin from the user's ChatGPT account can only be uninstalled: update
// and enable/disable are refused before anything runs or changes, and say
// why.
func TestCodex_Plugin_RemoteOnlyUninstalls(t *testing.T) {
	a, home, run := newTestAdapter(t)
	addRemotePlugin(t, home, "openai-curated-remote", "gmail", "0.1.10")
	orig := readFile(t, configFile(home))
	ctx := context.Background()
	const id = "gmail@openai-curated-remote"
	_, upErr := a.Plugins().Update(ctx, id)
	_, onErr := a.Plugins().SetEnabled(ctx, id, true)
	_, offErr := a.Plugins().SetEnabled(ctx, id, false)
	for _, err := range []error{upErr, onErr, offErr} {
		if !errors.Is(err, domain.ErrNotSupported) || !strings.Contains(err.Error(), "ChatGPT account") {
			t.Errorf("err = %v, want ErrNotSupported naming the ChatGPT account", err)
		}
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v", calls)
	}
	assertNoFileChange(t, home, orig)

	run.Responses = []execxtest.FakeResponse{{Result: execx.Result{Stdout: "removed\n"}}}
	if _, err := a.Plugins().Uninstall(ctx, id); err != nil {
		t.Fatal(err)
	}
	if calls := run.CallLog(); len(calls) != 1 || !slices.Equal(calls[0].Args, []string{"plugin", "remove", "--", id}) {
		t.Fatalf("calls = %+v, want codex plugin remove", calls)
	}
}

func TestCodex_PluginDisable_Golden(t *testing.T) {
	a, home, run := newTestAdapter(t)
	p := configFile(home)
	orig := readFile(t, p)
	res, err := a.Plugins().SetEnabled(context.Background(), "browser@openai-bundled", false)
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if want := golden(t, "plugin_disable.golden", home); got != want {
		t.Fatalf("config.toml differs from testdata/plugin_disable.golden\ngot:\n%s\nwant:\n%s", got, want)
	}
	// What the golden proves, spelled out: only the enabled line changes, and
	// the comments, key order and other tables are untouched.
	wantLines(t, orig, got, []string{"enabled = true"}, []string{"enabled = false"})
	if !strings.Contains(got, "# Plugins installed from the bundled and local marketplaces.\n[plugins.\"browser@openai-bundled\"]\nenabled = false\n") {
		t.Errorf("comment above the table lost:\n%s", got)
	}
	if bak := readFile(t, p+fsx.BackupSuffix); bak != orig {
		t.Errorf("%s = %q, want the original file", fsx.BackupSuffix, bak)
	}
	if res.File != p || !res.RestartHint || len(res.Commands) != 0 {
		t.Errorf("result = %+v, want File %s, a restart hint and no command", res, p)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Errorf("ran %+v; enable/disable is a file edit", calls)
	}
	plugins, err := a.Plugins().List(context.Background())
	if err != nil || plugins[0].Enabled == nil || *plugins[0].Enabled {
		t.Fatalf("plugins = %+v, %v", plugins, err)
	}

	// And back.
	if _, err := a.Plugins().SetEnabled(context.Background(), "browser@openai-bundled", true); err != nil {
		t.Fatal(err)
	}
	if readFile(t, p) != orig {
		t.Fatalf("enable did not restore the file:\n%s", readFile(t, p))
	}
}

// A plugin that is not installed has no table, and none is created for it.
func TestCodex_PluginSetEnabled_NotInstalled(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	orig := readFile(t, configFile(home))
	for _, on := range []bool{true, false} {
		if _, err := a.Plugins().SetEnabled(context.Background(), "fmt@local-mkt", on); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	}
	assertNoFileChange(t, home, orig)

	b := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := b.Plugins().SetEnabled(context.Background(), "fmt@local-mkt", true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing config: err = %v, want ErrNotFound", err)
	}
}

// A plugin table without an enabled key gets the line added after its
// header; nothing else changes.
func TestCodex_PluginEnable_AddsMissingKey(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	orig := "# Installed plugins.\n[plugins.\"quiet@m\"]\n\n[plugins.\"other@m\"]\nenabled = false\n"
	writeFile(t, configFile(home), orig)
	res, err := a.Plugins().SetEnabled(context.Background(), "quiet@m", true)
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, configFile(home))
	wantLines(t, orig, got, []string{}, []string{"enabled = true"})
	if want := "# Installed plugins.\n[plugins.\"quiet@m\"]\nenabled = true\n\n[plugins.\"other@m\"]\nenabled = false\n"; got != want {
		t.Fatalf("config.toml =\n%s\nwant\n%s", got, want)
	}
	if res.File != configFile(home) || !res.RestartHint {
		t.Fatalf("res = %+v", res)
	}
	plugins, err := a.Plugins().List(context.Background())
	if err != nil || len(plugins) != 2 || plugins[1].ID != "quiet@m" || plugins[1].Enabled == nil || !*plugins[1].Enabled {
		t.Fatalf("plugins = %+v, %v", plugins, err)
	}
}

func TestCodex_MCPAdd_Golden(t *testing.T) {
	a, home, run := newTestAdapter(t)
	p := configFile(home)
	orig := readFile(t, p)
	s := newServer("new")
	s.Extra = map[string]any{"startup_timeout_sec": 45, "env_vars": []string{"NEW_HINT"}}
	res, err := a.MCP().Add(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	if want := golden(t, "mcp_add.golden", home); got != want {
		t.Fatalf("config.toml differs from testdata/mcp_add.golden\ngot:\n%s\nwant:\n%s", got, want)
	}
	// What the golden proves, spelled out: the original document, comments,
	// key order and unrelated tables included, is kept byte for byte.
	if !strings.HasPrefix(got, orig) {
		t.Errorf("the original content changed:\n%s", got)
	}
	if bak := readFile(t, p+fsx.BackupSuffix); bak != orig {
		t.Errorf("%s = %q, want the original file", fsx.BackupSuffix, bak)
	}
	if res.File != p || !res.RestartHint || len(res.Commands) != 0 || strings.Contains(res.Output, "s3cret") {
		t.Errorf("result = %+v, want File %s, a restart hint, no command and no secret", res, p)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Errorf("ran %+v; an MCP add is a file edit", calls)
	}
	back, err := a.MCP().Get(context.Background(), "new")
	if err != nil {
		t.Fatal(err)
	}
	want := s
	want.Scope = domain.ScopeUser
	want.Extra = map[string]any{"startup_timeout_sec": int64(45), "env_vars": []any{"NEW_HINT"}}
	if !reflect.DeepEqual(back, want) {
		t.Fatalf("Get = %+v, want %+v", back, want)
	}
}

func TestCodex_MCPAdd_HTTPServerRoundTrips(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	s := domain.MCPServer{
		Name: "api", Transport: domain.TransportHTTP, URL: "https://api.example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer s3cret"}, Enabled: ptr(false),
		Extra: map[string]any{"bearer_token_env_var": "API_TOKEN"}, Scope: domain.ScopeUser,
	}
	if _, err := a.MCP().Add(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	got, err := a.MCP().Get(context.Background(), "api")
	if err != nil || !reflect.DeepEqual(got, s) {
		t.Fatalf("Get = %+v, %v; want %+v", got, err, s)
	}
}

func TestCodex_MCPAdd_CreatesConfigWhenMissing(t *testing.T) {
	home := t.TempDir()
	a := New(testOptions(t, home, &execxtest.Fake{}))
	if _, err := a.MCP().Add(context.Background(), newServer("new")); err != nil {
		t.Fatal(err)
	}
	got, err := a.MCP().List(context.Background())
	if err != nil || len(got) != 1 || got[0].Name != "new" || got[0].Env["NEW_TOKEN"] != "s3cret-value" {
		t.Fatalf("List = %+v, %v", got, err)
	}
	if _, err := os.Stat(configFile(home) + fsx.BackupSuffix); !os.IsNotExist(err) {
		t.Errorf("a backup of a file that did not exist: %v", err)
	}
}

func TestCodex_MCPAdd_DottedNameQuoted(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	if _, err := a.MCP().Add(context.Background(), newServer("a.b")); err != nil {
		t.Fatal(err)
	}
	text := readFile(t, configFile(home))
	if !strings.Contains(text, "\n[mcp_servers.\"a.b\"]\n") || !strings.Contains(text, "\n[mcp_servers.\"a.b\".env]\n") {
		t.Fatalf("header not quoted:\n%s", text)
	}
	got, err := a.MCP().Get(context.Background(), "a.b")
	if err != nil || got.Command != "npx" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := a.MCP().SetEnabled(context.Background(), "a.b", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.MCP().Get(context.Background(), "a.b"); got.Enabled == nil || *got.Enabled {
		t.Fatalf("Get = %+v, want disabled", got)
	}
}

func TestCodex_MCPAdd_Rejections(t *testing.T) {
	masked := newServer("new")
	masked.Env = map[string]string{"NEW_TOKEN": domain.SecretMask}
	badUTF8 := newServer("new")
	badUTF8.Env = map[string]string{"NEW_TOKEN": "s3cret\xff"}
	badHeader := domain.MCPServer{Name: "new", Transport: domain.TransportHTTP, URL: "https://x", Headers: map[string]string{"K": "s3cret\xff"}}
	for _, tt := range []struct {
		name string
		s    domain.MCPServer
		want error
	}{
		{"masked secret", masked, domain.ErrInvalidArgument},
		{"empty name", newServer(""), domain.ErrInvalidArgument},
		{"option-like name", newServer("-x"), domain.ErrInvalidArgument},
		{"name with space", newServer("a b"), domain.ErrInvalidArgument},
		{"no command", domain.MCPServer{Name: "x", Transport: domain.TransportStdio}, domain.ErrInvalidArgument},
		{"invalid UTF-8 env value", badUTF8, domain.ErrInvalidArgument},
		{"invalid UTF-8 header value", badHeader, domain.ErrInvalidArgument},
		{"sse", domain.MCPServer{Name: "x", Transport: domain.TransportSSE, URL: "https://x/sse"}, domain.ErrNotSupported},
		{"ws", domain.MCPServer{Name: "x", Transport: domain.TransportWS, URL: "wss://x"}, domain.ErrNotSupported},
		{"exists", newServer("node_repl"), domain.ErrConflict},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t)
			orig := readFile(t, configFile(home))
			_, err := a.MCP().Add(context.Background(), tt.s)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "fixture-token") {
				t.Errorf("error leaks a secret: %v", err)
			}
			assertNoFileChange(t, home, orig)
		})
	}
}

func TestCodex_MCPAdd_MalformedConfigWritesNothing(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, configFile(home), "[mcp_servers.x\ncommand = 1\n")
	_, err := a.MCP().Add(context.Background(), newServer("new"))
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || pe.Path != configFile(home) {
		t.Fatalf("err = %v, want a ParseError naming the file", err)
	}
	assertNoFileChange(t, home, "[mcp_servers.x\ncommand = 1\n")
}

// Servers that are not defined by a [header] cannot be edited in place;
// the error is surfaced and the file is never rewritten wholesale.
func TestCodex_MCP_UnsupportedLayoutSurfaced(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name, config string
		op           func(a *Adapter) error
	}{
		{"add under an inline table", "mcp_servers = { other = { command = \"o\" } }\n", func(a *Adapter) error {
			_, err := a.MCP().Add(ctx, newServer("new"))
			return err
		}},
		{"edit a dotted-key server", "[mcp_servers]\nx.command = \"o\"\n", func(a *Adapter) error {
			_, err := a.MCP().Update(ctx, domain.MCPServer{Name: "x", Transport: domain.TransportStdio, Command: "n"})
			return err
		}},
		{"disable a dotted-key server", "[mcp_servers]\nx.command = \"o\"\n", func(a *Adapter) error {
			_, err := a.MCP().SetEnabled(ctx, "x", false)
			return err
		}},
		{"disable an inline plugin", "[plugins]\n\"p@m\" = { enabled = true }\n", func(a *Adapter) error {
			_, err := a.Plugins().SetEnabled(ctx, "p@m", false)
			return err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t)
			writeFile(t, configFile(home), tt.config)
			if err := tt.op(a); !errors.Is(err, tomledit.ErrUnsupportedLayout) {
				t.Fatalf("err = %v, want ErrUnsupportedLayout", err)
			}
			assertNoFileChange(t, home, tt.config)
		})
	}
}

func TestCodex_MCPEdit_PreservesExtra(t *testing.T) {
	a, home, run := newTestAdapter(t)
	ctx := context.Background()
	orig := readFile(t, configFile(home))
	cur, err := a.MCP().Get(ctx, "node_repl")
	if err != nil {
		t.Fatal(err)
	}
	cur.Args = []string{"/opt/mcp/repl.js", "--strict"}
	cur.Env = map[string]string{"REPL_TOKEN": "rotated-token"}
	// The values a JSON client sends back for an unchanged Extra: a number
	// decodes as float64 and an array as []any of strings, which must not
	// rewrite `startup_timeout_sec = 30` as 30.0.
	cur.Extra = map[string]any{"startup_timeout_sec": float64(30), "env_vars": []any{"HOME_TOKEN"}}
	res, err := a.MCP().Update(ctx, cur)
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, configFile(home))
	wantLines(t, orig, got,
		[]string{`args = ["/opt/mcp/repl.js"]`, `env_vars = ["HOME_TOKEN"]`, `startup_timeout_sec = 30`, ``, `[mcp_servers.node_repl.env]`, `REPL_TOKEN = "fixture-token"`},
		[]string{`args = ["/opt/mcp/repl.js", "--strict"]`, `env_vars = ["HOME_TOKEN"]`, `startup_timeout_sec = 30`, ``, `[mcp_servers.node_repl.env]`, `REPL_TOKEN = "rotated-token"`})
	back, err := a.MCP().Get(ctx, "node_repl")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"startup_timeout_sec": int64(30), "env_vars": []any{"HOME_TOKEN"}}; !reflect.DeepEqual(back.Extra, want) {
		t.Fatalf("Extra = %#v, want %#v", back.Extra, want)
	}
	if res.File != configFile(home) || !res.RestartHint || len(res.Commands) != 0 || len(run.CallLog()) != 0 {
		t.Fatalf("res = %+v, calls = %+v; want a file edit", res, run.CallLog())
	}

	// The edit replaces the server: an Extra key the caller leaves out is
	// removed. An enabled flag it does not set is kept, and a changed Extra
	// value is written.
	docs, err := a.MCP().Get(ctx, "docs")
	if err != nil {
		t.Fatal(err)
	}
	before := readFile(t, configFile(home))
	docs.URL = "https://mcp.example.com/v2"
	docs.Extra, docs.Enabled = nil, nil
	if _, err := a.MCP().Update(ctx, docs); err != nil {
		t.Fatal(err)
	}
	wantLines(t, before, readFile(t, configFile(home)),
		[]string{`url = "https://mcp.example.com/mcp"`, `bearer_token_env_var = "DOCS_TOKEN"`},
		[]string{`url = "https://mcp.example.com/v2"`})
	if got, _ := a.MCP().Get(ctx, "docs"); got.Extra != nil || got.Enabled == nil || *got.Enabled {
		t.Fatalf("docs = %+v, want no Extra and still disabled", got)
	}
	back.Extra["startup_timeout_sec"] = 60
	if _, err := a.MCP().Update(ctx, back); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(t, configFile(home)), "\nstartup_timeout_sec = 60\n") {
		t.Fatalf("changed Extra value not written:\n%s", readFile(t, configFile(home)))
	}
}

// A server edited across a transport switch keeps none of the old
// transport's keys: Codex refuses a table that mixes them.
func TestCodex_MCPEdit_TransportSwitchDropsOldKeys(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()

	// stdio -> http: command, args, env and env_vars go.
	toHTTP := domain.MCPServer{
		Name: "node_repl", Transport: domain.TransportHTTP, URL: "https://repl.example.com/mcp",
		Extra: map[string]any{"startup_timeout_sec": float64(30)}, Scope: domain.ScopeUser,
	}
	if _, err := a.MCP().Update(ctx, toHTTP); err != nil {
		t.Fatal(err)
	}
	// http -> stdio: url, http_headers and bearer_token_env_var go.
	toStdio := domain.MCPServer{Name: "docs", Transport: domain.TransportStdio, Command: "docs-mcp", Scope: domain.ScopeUser}
	if _, err := a.MCP().Update(ctx, toStdio); err != nil {
		t.Fatal(err)
	}

	got, err := a.MCP().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.MCPServer{
		{Name: "docs", Transport: domain.TransportStdio, Command: "docs-mcp", Enabled: ptr(false), Scope: domain.ScopeUser},
		{
			Name: "node_repl", Transport: domain.TransportHTTP, URL: "https://repl.example.com/mcp",
			Extra: map[string]any{"startup_timeout_sec": int64(30)}, Scope: domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	text := readFile(t, configFile(home))
	for _, gone := range []string{`command = "node"`, "env_vars", "REPL_TOKEN", "[mcp_servers.node_repl.env]",
		"https://mcp.example.com/mcp", "bearer_token_env_var", "X-Api-Key", "[mcp_servers.docs.http_headers]"} {
		if strings.Contains(text, gone) {
			t.Errorf("%q is still in config.toml:\n%s", gone, text)
		}
	}
	for _, kept := range []string{"# Codex configuration for artio tests", "[desktop]\ntheme = \"dark\"\n",
		"# Trusted project directories.\n[projects.\"/srv/app\"]\n", "startup_timeout_sec = 30\n"} {
		if !strings.Contains(text, kept) {
			t.Errorf("%q is missing from config.toml:\n%s", kept, text)
		}
	}
}

// R32: a whole-number float64, which is how JSON numbers decode, is written
// as a TOML integer; other floats stay floats, and a value kept from the
// file keeps its spelling.
func TestCodex_MCPExtra_WholeFloatsWrittenAsIntegers(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	s := newServer("new")
	s.Extra = map[string]any{
		"startup_timeout_sec": float64(45), "ratio": float64(2.5),
		"ports": []any{float64(1), float64(2)}, "limits": map[string]any{"max": float64(3)},
	}
	if _, err := a.MCP().Add(ctx, s); err != nil {
		t.Fatal(err)
	}
	text := readFile(t, configFile(home))
	for _, line := range []string{"\nstartup_timeout_sec = 45\n", "\nratio = 2.5\n", "\nports = [1, 2]\n", "\n[mcp_servers.new.limits]\nmax = 3\n"} {
		if !strings.Contains(text, line) {
			t.Errorf("missing %q:\n%s", line, text)
		}
	}

	// An edit that changes the value writes the integer too.
	cur, err := a.MCP().Get(ctx, "node_repl")
	if err != nil {
		t.Fatal(err)
	}
	cur.Extra = map[string]any{"startup_timeout_sec": float64(60), "env_vars": []any{"HOME_TOKEN"}}
	if _, err := a.MCP().Update(ctx, cur); err != nil {
		t.Fatal(err)
	}
	if text := readFile(t, configFile(home)); !strings.Contains(text, "\nstartup_timeout_sec = 60\n") {
		t.Fatalf("startup_timeout_sec not written as an integer:\n%s", text)
	}

	// A float the file already spells 60.0, sent back as 60, is left alone.
	writeFile(t, configFile(home), "[mcp_servers.x]\ncommand = \"x\"\ntool_timeout_sec = 60.0\n")
	cur, err = a.MCP().Get(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	cur.Extra = map[string]any{"tool_timeout_sec": float64(60)}
	if _, err := a.MCP().Update(ctx, cur); err != nil {
		t.Fatal(err)
	}
	if text := readFile(t, configFile(home)); text != "[mcp_servers.x]\ncommand = \"x\"\ntool_timeout_sec = 60.0\n" {
		t.Fatalf("stored float rewritten:\n%s", text)
	}
}

func TestCodex_MCPEdit_MissingAndMasked(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	orig := readFile(t, configFile(home))
	if _, err := a.MCP().Update(context.Background(), newServer("nope")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	s := newServer("node_repl")
	s.Env = map[string]string{"REPL_TOKEN": domain.SecretMask}
	if _, err := a.MCP().Update(context.Background(), s); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v, want ErrInvalidArgument", err)
	}
	assertNoFileChange(t, home, orig)

	b := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := b.MCP().Update(context.Background(), newServer("x")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing config: err = %v, want ErrNotFound", err)
	}
}

func TestCodex_MCPSetEnabled(t *testing.T) {
	a, home, run := newTestAdapter(t)
	ctx := context.Background()
	orig := readFile(t, configFile(home))
	res, err := a.MCP().SetEnabled(ctx, "node_repl", false)
	if err != nil {
		t.Fatal(err)
	}
	after := readFile(t, configFile(home))
	wantLines(t, orig, after, []string{}, []string{"enabled = false"})
	if !strings.Contains(after, "startup_timeout_sec = 30\nenabled = false\n\n[mcp_servers.node_repl.env]\n") {
		t.Fatalf("enabled not added after the table's last key:\n%s", after)
	}
	if res.File != configFile(home) || !res.RestartHint || len(res.Commands) != 0 {
		t.Fatalf("res = %+v", res)
	}

	if _, err := a.MCP().SetEnabled(ctx, "docs", true); err != nil {
		t.Fatal(err)
	}
	wantLines(t, after, readFile(t, configFile(home)), []string{"enabled = false"}, []string{"enabled = true"})
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v; enable/disable is a file edit", calls)
	}
}

func TestCodex_MCPSetEnabled_Missing(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	orig := readFile(t, configFile(home))
	if _, err := a.MCP().SetEnabled(context.Background(), "nope", false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if _, err := a.MCP().SetEnabled(context.Background(), "", false); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v, want ErrInvalidArgument", err)
	}
	assertNoFileChange(t, home, orig)

	b := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := b.MCP().SetEnabled(context.Background(), "x", true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing config: err = %v, want ErrNotFound", err)
	}
}

func TestCodex_MCPRemove(t *testing.T) {
	ctx := context.Background()
	a, _, run := newTestAdapter(t)
	if _, err := a.MCP().Remove(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v for a missing server", calls)
	}

	// Whatever codex prints, the server's secrets never come back.
	run.Responses = []execxtest.FakeResponse{{Result: execx.Result{Stdout: "removed node_repl (REPL_TOKEN=fixture-token)\n"}}}
	res, err := a.MCP().Remove(ctx, "node_repl")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "fixture-token") || !strings.Contains(res.Output, domain.SecretMask) {
		t.Fatalf("Output = %q, want the secret masked", res.Output)
	}
	b, _, brun := newTestAdapter(t)
	brun.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "error near X-Api-Key = \"fixture-key\"\n", ExitCode: 1},
		Err:    &execx.ExitError{Cmd: []string{"codex"}, ExitCode: 1, Stderr: "error near X-Api-Key = \"fixture-key\"\n"},
	}}
	res, err = b.MCP().Remove(ctx, "docs")
	var ce *domain.CommandError
	if !errors.As(err, &ce) || strings.Contains(err.Error(), "fixture-key") || strings.Contains(ce.Stderr, "fixture-key") ||
		strings.Contains(res.Output, "fixture-key") {
		t.Fatalf("res = %+v, err = %v; want a CommandError with the secret masked", res, err)
	}
	for _, c := range slices.Concat(run.CallLog(), brun.CallLog()) {
		if strings.Contains(strings.Join(c.Args, " "), "fixture") || c.Stdin != "" {
			t.Fatalf("call %+v carries a secret", c)
		}
	}
}

func TestCodex_SkillDelete(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	skills := filepath.Join(home, ".codex", "skills")
	if _, err := a.Skills().Delete(ctx, "../etc"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("traversal err = %v", err)
	}
	if _, err := a.Skills().Delete(ctx, ".system"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf(".system err = %v", err)
	}
	if _, err := a.Skills().Delete(ctx, "sys1"); !errors.Is(err, domain.ErrReadOnly) {
		t.Fatalf("built-in skill err = %v, want ErrReadOnly", err)
	}
	if _, err := a.Skills().Delete(ctx, "b1"); !errors.Is(err, domain.ErrReadOnly) {
		t.Fatalf("plugin skill err = %v, want ErrReadOnly", err)
	}
	if _, err := a.Skills().Delete(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(skills, ".system", "sys1", "SKILL.md")); err != nil {
		t.Fatalf("built-in skill touched: %v", err)
	}
	res, err := a.Skills().Delete(ctx, "u1")
	if err != nil || res.File != filepath.Join(skills, "u1") {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(skills, "u1")); !os.IsNotExist(err) {
		t.Fatalf("u1 still there: %v", err)
	}
	// A shared skill loses only its link.
	if _, err := a.Skills().Delete(ctx, "s2"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(skills, "s2")); !os.IsNotExist(err) {
		t.Fatalf("s2 link still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "s2", "SKILL.md")); err != nil {
		t.Fatalf("shared skill target removed: %v", err)
	}
}

func TestCodex_SkillUpdate(t *testing.T) {
	a, home, run := newTestAdapter(t)
	ctx := context.Background()
	for name, want := range map[string]error{
		"sys1": domain.ErrReadOnly, "b1": domain.ErrReadOnly, "u1": domain.ErrNotSupported,
		"../x": domain.ErrInvalidArgument, "nope": domain.ErrNotFound,
	} {
		if _, err := a.Skills().Update(ctx, name); !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", name, err, want)
		}
	}
	// A plugin skill points at its plugin, unless the plugin comes from the
	// user's ChatGPT account and cannot be updated either.
	if _, err := a.Skills().Update(ctx, "b1"); err == nil || !strings.Contains(err.Error(), "update plugin browser@openai-bundled instead") {
		t.Errorf("b1: err = %v, want it to point at its plugin", err)
	}
	writeFile(t, filepath.Join(addRemotePlugin(t, home, "openai-curated-remote", "pages", "0.1.50"), "0.1.50", "skills", "p1", "SKILL.md"),
		"---\nname: p1\ndescription: Pages skill.\n---\n")
	_, err := a.Skills().Update(ctx, "p1")
	if !errors.Is(err, domain.ErrReadOnly) || !strings.Contains(err.Error(), "ChatGPT account") || strings.Contains(err.Error(), "update plugin") {
		t.Errorf("p1: err = %v, want ErrReadOnly naming the ChatGPT account, without update advice", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v", calls)
	}
	if _, err := a.Skills().Update(ctx, "s2"); err != nil {
		t.Fatal(err)
	}
	calls := run.CallLog()
	if len(calls) != 1 || calls[0].Path != "/fake/bin/npx" || calls[0].Dir != home ||
		!slices.Equal(calls[0].Args, []string{"--yes", "skills@1", "update", "-g", "s2"}) {
		t.Fatalf("calls = %+v, want the shared skills installer", calls)
	}
}

func TestCodex_SetSourceNotSupported(t *testing.T) {
	a, _, run := newTestAdapter(t)
	src := domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/moved"}
	_, err := a.Marketplaces().SetSource(context.Background(), "m1", src)
	if !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("err = %v, want ErrNotSupported", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("calls = %+v, want none", calls)
	}
}
