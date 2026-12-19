package omp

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
)

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: a test file under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mcpFile(home string) string { return filepath.Join(home, ".omp", "agent", "mcp.json") }

// newServer is a stdio server with a secret in its env.
func newServer(name string) domain.MCPServer {
	return domain.MCPServer{
		Name: name, Transport: domain.TransportStdio, Command: "npx",
		Args: []string{"-y", "new-server"},
		Env:  map[string]string{"NEW_TOKEN": "s3cret-value"},
	}
}

func TestOMP_MutationArgv(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		run  func(a *Adapter) (domain.OpResult, error)
		want []string
	}{
		{"marketplace add github", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"})
		}, []string{"plugin", "marketplace", "add", "owner/repo"}},
		{"marketplace add git", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/t/p.git"})
		}, []string{"plugin", "marketplace", "add", "https://git.example.com/t/p.git"}},
		{"marketplace add local", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/srv/plugins"})
		}, []string{"plugin", "marketplace", "add", "/srv/plugins"}},
		{"marketplace remove", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Remove(ctx, "official")
		}, []string{"plugin", "marketplace", "remove", "official"}},
		{"marketplace update", func(a *Adapter) (domain.OpResult, error) {
			return a.Marketplaces().Update(ctx, "official")
		}, []string{"plugin", "marketplace", "update", "official"}},
		// The target is the full plugin ID: omp tells marketplace plugins from
		// npm packages by matching it against the installed full IDs.
		{"plugin install", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Install(ctx, "other@official")
		}, []string{"plugin", "install", "other@official"}},
		{"plugin install scoped npm", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Install(ctx, "@scope/pkg")
		}, []string{"plugin", "install", "@scope/pkg"}},
		{"plugin uninstall", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Uninstall(ctx, "gopls-lsp@official")
		}, []string{"plugin", "uninstall", "gopls-lsp@official"}},
		{"plugin enable", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().SetEnabled(ctx, "gopls-lsp@official", true)
		}, []string{"plugin", "enable", "gopls-lsp@official"}},
		{"plugin disable npm", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().SetEnabled(ctx, "superpowers", false)
		}, []string{"plugin", "disable", "superpowers"}},
		{"plugin disable scoped npm", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().SetEnabled(ctx, "@scope/pkg", false)
		}, []string{"plugin", "disable", "@scope/pkg"}},
		// An npm plugin has no marketplace to refresh: omp asks the registry.
		{"plugin upgrade npm", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Update(ctx, "superpowers")
		}, []string{"plugin", "upgrade", "superpowers"}},
		{"plugin upgrade scoped npm", func(a *Adapter) (domain.OpResult, error) {
			return a.Plugins().Update(ctx, "@scope/pkg")
		}, []string{"plugin", "upgrade", "@scope/pkg"}},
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
				t.Fatalf("call = %+v, want %s %v with no stdin or env", c, a.o.Binary, tt.want)
			}
			if !reflect.DeepEqual(res.Commands, [][]string{append([]string{a.o.Binary}, tt.want...)}) {
				t.Fatalf("Commands = %v", res.Commands)
			}
			for _, bad := range []string{"--yes", "-y", "--force", "--set", "--enable", "--disable", "--"} {
				if slices.Contains(c.Args, bad) {
					t.Errorf("argv has %s", bad)
				}
			}
		})
	}
}

// `omp plugin upgrade` reads the local copy of the marketplace, however old,
// so the copy is refreshed first.
func TestOMP_PluginUpdate_RefreshesMarketplaceFirst(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{
		{Result: execx.Result{Stdout: "refreshed\n"}},
		{Result: execx.Result{Stdout: "upgraded\n"}},
	}
	res, err := a.Plugins().Update(context.Background(), "gopls-lsp@official")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{a.o.Binary, "plugin", "marketplace", "update", "official"},
		{a.o.Binary, "plugin", "upgrade", "gopls-lsp@official"},
	}
	var ran [][]string
	for _, c := range run.CallLog() {
		ran = append(ran, append([]string{c.Path}, c.Args...))
	}
	if !reflect.DeepEqual(ran, want) || !reflect.DeepEqual(res.Commands, want) {
		t.Fatalf("ran %q, Commands = %q, want both %q", ran, res.Commands, want)
	}
	if res.Output != "refreshed\nupgraded\n" {
		t.Fatalf("Output = %q, want both commands'", res.Output)
	}
}

// After a failed refresh, `omp plugin upgrade` would install the old version
// again and exit 0.
func TestOMP_PluginUpdate_FailedRefreshStops(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "repository not found\n", ExitCode: 1},
		Err:    &execx.ExitError{Cmd: []string{"omp"}, ExitCode: 1, Stderr: "repository not found\n"},
	}}
	res, err := a.Plugins().Update(context.Background(), "gopls-lsp@official")
	var ce *domain.CommandError
	if !errors.As(err, &ce) || ce.Stderr != "repository not found\n" {
		t.Fatalf("err = %v, want the refresh's failure", err)
	}
	if calls := run.CallLog(); len(calls) != 1 || len(res.Commands) != 1 {
		t.Fatalf("calls = %+v, Commands = %q, want only the refresh", calls, res.Commands)
	}
}

func TestOMP_CapabilityCommandsMatchArgv(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	caps := a.capabilities()
	want := map[[2]string]string{
		{"marketplace", "add"}:    "omp plugin marketplace add <source>",
		{"marketplace", "remove"}: "omp plugin marketplace remove <name>",
		{"marketplace", "update"}: "omp plugin marketplace update <name>",
		{"plugin", "add"}:         "omp plugin install <id>",
		{"plugin", "remove"}:      "omp plugin uninstall <id>",
		{"plugin", "enable"}:      "omp plugin enable <id>",
		{"plugin", "disable"}:     "omp plugin disable <id>",
		{"plugin", "update"}:      "omp plugin marketplace update <marketplace> (marketplace plugins only) && omp plugin upgrade <id>",
	}
	for k, cmd := range want {
		if got := caps.Get(domain.ResourceKind(k[0]), domain.Action(k[1])).Command; got != cmd {
			t.Errorf("%v command = %q, want %q", k, got, cmd)
		}
	}
}

func TestOMP_CLIRejectsUnsafeValues(t *testing.T) {
	ctx := context.Background()
	ops := map[string]func(a *Adapter, v string) error{
		"marketplace remove": func(a *Adapter, v string) error { _, err := a.Marketplaces().Remove(ctx, v); return err },
		"marketplace update": func(a *Adapter, v string) error { _, err := a.Marketplaces().Update(ctx, v); return err },
		"plugin install":     func(a *Adapter, v string) error { _, err := a.Plugins().Install(ctx, v); return err },
		"plugin uninstall":   func(a *Adapter, v string) error { _, err := a.Plugins().Uninstall(ctx, v); return err },
		"plugin enable":      func(a *Adapter, v string) error { _, err := a.Plugins().SetEnabled(ctx, v, true); return err },
		"plugin disable":     func(a *Adapter, v string) error { _, err := a.Plugins().SetEnabled(ctx, v, false); return err },
		"plugin upgrade":     func(a *Adapter, v string) error { _, err := a.Plugins().Update(ctx, v); return err },
	}
	// Empty values would make marketplace update and plugin upgrade act on
	// every item. A bad ID with a good marketplace must not refresh it first.
	for name, op := range ops {
		for _, v := range []string{"", "-x", "--all", "a b", "a\tb", "a\nb", "a\x00b", "a\xffb", "-x@m", "a b@m"} {
			t.Run(name+" "+strings.NewReplacer("\x00", "NUL", "\xff", "BAD").Replace(v), func(t *testing.T) {
				a, _, run := newTestAdapter(t)
				if err := op(a, v); !errors.Is(err, domain.ErrInvalidArgument) {
					t.Fatalf("err = %v, want ErrInvalidArgument", err)
				}
				if calls := run.CallLog(); len(calls) != 0 {
					t.Fatalf("ran %+v", calls)
				}
			})
		}
	}
}

func TestOMP_MarketplaceAddRejectsBadSources(t *testing.T) {
	for _, tt := range []struct {
		name string
		src  domain.MarketplaceSource
		want error
	}{
		{"unknown type", domain.MarketplaceSource{Type: "weird", Value: "x"}, domain.ErrInvalidArgument},
		{"option-like", domain.MarketplaceSource{Type: domain.SourceGit, Value: "--upload-pack=x"}, domain.ErrInvalidArgument},
		{"bad github", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "nope"}, domain.ErrInvalidArgument},
		{"relative local", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "rel/path"}, domain.ErrInvalidArgument},
		{"whitespace in git url", domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/a b.git"}, domain.ErrInvalidArgument},
		{"ref", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: "v1"}, domain.ErrNotSupported},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			if _, err := a.Marketplaces().Add(context.Background(), tt.src); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if calls := run.CallLog(); len(calls) != 0 {
				t.Fatalf("ran %+v", calls)
			}
		})
	}
}

func TestOMP_CLIFailureAndMissingBinary(t *testing.T) {
	a, _, run := newTestAdapter(t)
	run.Responses = []execxtest.FakeResponse{{
		Result: execx.Result{Stderr: "boom\n", ExitCode: 1},
		Err:    &execx.ExitError{Cmd: []string{"omp"}, ExitCode: 1, Stderr: "boom\n"},
	}}
	res, err := a.Plugins().Install(context.Background(), "other@official")
	var ce *domain.CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 1 || !strings.Contains(ce.Stderr, "boom") {
		t.Fatalf("err = %v, want a CommandError with stderr", err)
	}
	if len(res.Commands) != 1 {
		t.Fatalf("Commands = %v", res.Commands)
	}

	o := testOptions(t, copyHome(t), &execxtest.Fake{})
	o.Binary = ""
	if _, err := New(o).Plugins().Install(context.Background(), "other@official"); !errors.Is(err, domain.ErrBinaryNotFound) {
		t.Fatalf("err = %v, want ErrBinaryNotFound", err)
	}
}

// With a ConfigDir override the omp CLI would change ~/.omp, not the
// directory artio reads, and no OMP environment variable is documented to
// move it; so no CLI-backed change runs.
func TestOMP_ConfigDirOverrideRefusesCLI(t *testing.T) {
	ctx := context.Background()
	run := &execxtest.Fake{}
	o := testOptions(t, t.TempDir(), run)
	o.ConfigDir = filepath.Join(t.TempDir(), "profile")
	a := New(o)
	ops := map[string]func() error{
		"marketplace add": func() error {
			_, err := a.Marketplaces().Add(ctx, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo"})
			return err
		},
		"marketplace remove": func() error { _, err := a.Marketplaces().Remove(ctx, "m"); return err },
		"marketplace update": func() error { _, err := a.Marketplaces().Update(ctx, "m"); return err },
		"plugin install":     func() error { _, err := a.Plugins().Install(ctx, "p@m"); return err },
		"plugin uninstall":   func() error { _, err := a.Plugins().Uninstall(ctx, "p@m"); return err },
		"plugin enable":      func() error { _, err := a.Plugins().SetEnabled(ctx, "p@m", true); return err },
		"plugin disable":     func() error { _, err := a.Plugins().SetEnabled(ctx, "p@m", false); return err },
		"plugin upgrade":     func() error { _, err := a.Plugins().Update(ctx, "p@m"); return err },
	}
	for name, op := range ops {
		err := op()
		if !errors.Is(err, domain.ErrNotSupported) || !strings.Contains(err.Error(), "omp CLI cannot target an overridden config dir") {
			t.Errorf("%s: err = %v, want ErrNotSupported naming the override", name, err)
		}
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v", calls)
	}

	// File-backed changes still edit the overridden directory.
	if _, err := a.MCP().Add(ctx, newServer("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(o.ConfigDir, "agent", "mcp.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(o.Home, ".omp")); !os.IsNotExist(err) {
		t.Fatalf("~/.omp was touched: %v", err)
	}
}

// An explicit override equal to the default location is not an override.
func TestOMP_ConfigDirOverrideEqualToDefaultRunsCLI(t *testing.T) {
	run := &execxtest.Fake{}
	o := testOptions(t, t.TempDir(), run)
	o.ConfigDir = filepath.Join(o.Home, ".omp") + "/"
	if _, err := New(o).Plugins().Install(context.Background(), "p@m"); err != nil {
		t.Fatal(err)
	}
	if len(run.CallLog()) != 1 {
		t.Fatalf("calls = %+v", run.CallLog())
	}
}

func TestOMP_MCPAdd_GoldenPreservesFile(t *testing.T) {
	a, home, run := newTestAdapter(t)
	p := mcpFile(home)
	orig := readFile(t, p)
	res, err := a.MCP().Add(context.Background(), domain.MCPServer{
		Name: "new", Transport: domain.TransportStdio, Command: "npx",
		Args: []string{"-y", "new-server"}, Env: map[string]string{"NEW_TOKEN": "s3cret-value"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	want := readFile(t, filepath.Join("testdata", "mcp_add.golden"))
	if got != want {
		t.Fatalf("mcp.json differs from testdata/mcp_add.golden\ngot:\n%s\nwant:\n%s", got, want)
	}
	// What the golden proves, spelled out: the $schema key, its comment, the
	// key order and the existing servers' bytes are untouched.
	if !strings.HasPrefix(got, "{\n  \"$schema\": \"https://example.com/omp/mcp.schema.json\",\n  // servers OMP loads at startup\n  \"mcpServers\": {\n    \"fs\"") {
		t.Errorf("head of file changed:\n%s", got)
	}
	if strings.Index(got, `"fs"`) > strings.Index(got, `"docs"`) || strings.Index(got, `"docs"`) > strings.Index(got, `"new"`) {
		t.Errorf("key order changed:\n%s", got)
	}
	if bak := readFile(t, p+".artio.bak"); bak != orig {
		t.Errorf(".artio.bak = %q, want the original file", bak)
	}
	if _, err := os.Stat(filepath.Join(home, ".omp", "agent", "mcp.json.lock")); err != nil {
		t.Errorf("lock file: %v", err)
	}
	if res.File != p || !res.RestartHint {
		t.Errorf("result = %+v, want File %s and a restart hint", res, p)
	}
	if len(res.Commands) != 0 || strings.Contains(res.Output, "s3cret") {
		t.Errorf("result = %+v: no command runs and nothing echoes the secret", res)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Errorf("ran %+v; an MCP edit is a file edit", calls)
	}
}

func TestOMP_MCPAdd_CreatesFileWhenMissing(t *testing.T) {
	home := t.TempDir()
	a := New(testOptions(t, home, &execxtest.Fake{}))
	if _, err := a.MCP().Add(context.Background(), newServer("new")); err != nil {
		t.Fatal(err)
	}
	got, err := a.MCP().List(context.Background())
	if err != nil || len(got) != 1 || got[0].Name != "new" || got[0].Env["NEW_TOKEN"] != "s3cret-value" {
		t.Fatalf("List = %+v, %v", got, err)
	}
	if _, err := os.Stat(mcpFile(home) + ".artio.bak"); !os.IsNotExist(err) {
		t.Errorf("a backup of a file that did not exist: %v", err)
	}
}

func TestOMP_MCPAdd_FileWithoutServersKey(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, mcpFile(home), "{\n  \"$schema\": \"x\"\n}\n")
	if _, err := a.MCP().Add(context.Background(), newServer("new")); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, mcpFile(home))
	if !strings.Contains(got, `"$schema": "x"`) || !strings.Contains(got, `"mcpServers"`) {
		t.Fatalf("file = %s", got)
	}
	if list, err := a.MCP().List(context.Background()); err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
}

func TestOMP_MCPAdd_NameWithSlash(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	if _, err := a.MCP().Add(context.Background(), newServer("a/b")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(t, mcpFile(home)), `"a/b": {`) {
		t.Fatalf("file = %s", readFile(t, mcpFile(home)))
	}
	got, err := a.MCP().Get(context.Background(), "a/b")
	if err != nil || got.Command != "npx" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := a.MCP().Remove(context.Background(), "a/b"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MCP().Get(context.Background(), "a/b"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestOMP_MCPAdd_Rejections(t *testing.T) {
	masked := newServer("new")
	masked.Env = map[string]string{"NEW_TOKEN": domain.SecretMask}
	for _, tt := range []struct {
		name string
		s    domain.MCPServer
		want error
	}{
		{"masked secret", masked, domain.ErrInvalidArgument},
		{"empty name", newServer(""), domain.ErrInvalidArgument},
		{"no command", domain.MCPServer{Name: "x", Transport: domain.TransportStdio}, domain.ErrInvalidArgument},
		{"exists", newServer("fs"), domain.ErrConflict},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t)
			orig := readFile(t, mcpFile(home))
			_, err := a.MCP().Add(context.Background(), tt.s)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "fixture-key") {
				t.Errorf("error leaks a secret: %v", err)
			}
			if readFile(t, mcpFile(home)) != orig {
				t.Error("file changed")
			}
			if _, err := os.Stat(mcpFile(home) + ".artio.bak"); !os.IsNotExist(err) {
				t.Errorf("backup written: %v", err)
			}
		})
	}
}

func TestOMP_MCPAdd_MalformedFileWritesNothing(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	writeFile(t, mcpFile(home), `{ "mcpServers": { broken`)
	_, err := a.MCP().Add(context.Background(), newServer("new"))
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || pe.Path != mcpFile(home) {
		t.Fatalf("err = %v, want a ParseError naming the file", err)
	}
	if readFile(t, mcpFile(home)) != `{ "mcpServers": { broken` {
		t.Error("file changed")
	}
}

func TestOMP_MCPEdit_KeepsExtraKeys(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	cur, err := a.MCP().Get(context.Background(), "fs")
	if err != nil {
		t.Fatal(err)
	}
	cur.Args = []string{"-y", "@modelcontextprotocol/server-filesystem", "/srv"}
	cur.Env = map[string]string{"API_KEY": "rotated-key"}
	res, err := a.MCP().Update(context.Background(), cur)
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.MCP().Get(context.Background(), "fs")
	if err != nil {
		t.Fatal(err)
	}
	want := cur
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got.Extra["alwaysLoad"] != true || got.Extra["timeout"] != float64(600000) {
		t.Fatalf("extra keys lost: %+v", got.Extra)
	}
	text := readFile(t, mcpFile(home))
	if !strings.Contains(text, "$schema") || !strings.Contains(text, "// servers OMP loads at startup") ||
		!strings.Contains(text, `"docs"`) || strings.Contains(text, "fixture-key") {
		t.Fatalf("file = %s", text)
	}
	if res.File != mcpFile(home) || len(res.Commands) != 0 {
		t.Fatalf("res = %+v", res)
	}
}

// TestOMP_MCPEdit_LayoutGolden pins I1: an edit changes the server member
// by member, so changing one env value changes only that value's bytes. The
// comment inside the server, the key order, the inline arrays and objects
// survive, and no "type" is added to a server that had none.
func TestOMP_MCPEdit_LayoutGolden(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	input := readFile(t, filepath.Join("testdata", "mcp_edit_layout.input"))
	writeFile(t, mcpFile(home), input)
	cur, err := a.MCP().Get(context.Background(), "fs")
	if err != nil {
		t.Fatal(err)
	}
	cur.Env["API_KEY"] = "rotated-key"
	if _, err := a.MCP().Update(context.Background(), cur); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, mcpFile(home))
	want := readFile(t, filepath.Join("testdata", "mcp_edit_layout.golden"))
	if got != want {
		t.Fatalf("mcp.json differs from testdata/mcp_edit_layout.golden\ngot:\n%s\nwant:\n%s", got, want)
	}
	// What the golden proves, spelled out: only the edited value changed.
	if want != strings.Replace(input, `"fixture-key"`, `"rotated-key"`, 1) {
		t.Fatal("the golden must differ from the input by the edited value only")
	}

	// Switching the transport does write the type the file now needs.
	cur.Transport, cur.Command, cur.Args, cur.Env, cur.URL = domain.TransportHTTP, "", nil, nil, "https://fs.example.com/mcp"
	if _, err := a.MCP().Update(context.Background(), cur); err != nil {
		t.Fatal(err)
	}
	got = readFile(t, mcpFile(home))
	if !strings.Contains(got, `"type": "http"`) || strings.Contains(got, `"command"`) || !strings.Contains(got, "// started by OMP itself") {
		t.Fatalf("after the switch:\n%s", got)
	}
	if back, err := a.MCP().Get(context.Background(), "fs"); err != nil || back.Transport != domain.TransportHTTP || back.URL != cur.URL {
		t.Fatalf("Get = %+v, %v", back, err)
	}
}

func TestOMP_MCPEdit_MissingAndMasked(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	orig := readFile(t, mcpFile(home))
	if _, err := a.MCP().Update(context.Background(), newServer("nope")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	s := newServer("fs")
	s.Env = map[string]string{"API_KEY": domain.SecretMask}
	if _, err := a.MCP().Update(context.Background(), s); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v, want ErrInvalidArgument", err)
	}
	if readFile(t, mcpFile(home)) != orig {
		t.Error("file changed")
	}
}

func TestOMP_MCPRemove(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	res, err := a.MCP().Remove(context.Background(), "fs")
	if err != nil {
		t.Fatal(err)
	}
	text := readFile(t, mcpFile(home))
	if strings.Contains(text, `"fs"`) || strings.Contains(text, "fixture-key") || !strings.Contains(text, `"docs"`) ||
		!strings.Contains(text, "$schema") || !strings.Contains(text, "// servers OMP loads at startup") {
		t.Fatalf("file = %s", text)
	}
	if res.File != mcpFile(home) || !res.RestartHint {
		t.Fatalf("res = %+v", res)
	}
	if _, err := a.MCP().Remove(context.Background(), "fs"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if _, err := a.MCP().Remove(context.Background(), ""); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v, want ErrInvalidArgument", err)
	}
}

func TestOMP_MCPRemove_MissingFile(t *testing.T) {
	a := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := a.MCP().Remove(context.Background(), "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestOMP_MCPSetEnabledUnsupported(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	for _, on := range []bool{true, false} {
		if _, err := a.MCP().SetEnabled(context.Background(), "fs", on); !errors.Is(err, domain.ErrNotSupported) {
			t.Fatalf("err = %v, want ErrNotSupported", err)
		}
	}
}

func TestOMP_SkillDelete(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	ctx := context.Background()
	if _, err := a.Skills().Delete(ctx, "../etc"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("traversal err = %v", err)
	}
	if _, err := a.Skills().Delete(ctx, "lsp"); !errors.Is(err, domain.ErrReadOnly) {
		t.Fatalf("plugin skill err = %v, want ErrReadOnly", err)
	}
	if _, err := a.Skills().Delete(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if _, err := a.Skills().Delete(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".omp", "agent", "skills", "s1")); !os.IsNotExist(err) {
		t.Fatalf("s1 still there: %v", err)
	}
}

func TestOMP_SkillUpdate(t *testing.T) {
	a, _, run := newTestAdapter(t)
	ctx := context.Background()
	if _, err := a.Skills().Update(ctx, "lsp"); !errors.Is(err, domain.ErrReadOnly) {
		t.Fatalf("plugin skill err = %v, want ErrReadOnly", err)
	}
	if _, err := a.Skills().Update(ctx, "s1"); !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("user skill err = %v, want ErrNotSupported", err)
	}
	if _, err := a.Skills().Update(ctx, "../x"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("traversal err = %v", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v", calls)
	}
}
