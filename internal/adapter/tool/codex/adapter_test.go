package codex

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

var _ port.ToolAdapter = (*Adapter)(nil)

// homeToken stands for the temp home in fixture files; copyHome replaces it,
// because config.toml records a local marketplace by its absolute path.
const homeToken = "@HOME@"

// copyHome copies testdata/home into a fresh temp dir, recreating symlinks
// as symlinks and replacing homeToken in files, and returns the new home.
func copyHome(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join("testdata", "home")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, out) //nolint:gosec // G122: copying a checked-in fixture into a fresh temp dir
		case d.IsDir():
			return os.MkdirAll(out, 0o750)
		default:
			b, err := os.ReadFile(p) //nolint:gosec // G304: test fixture
			if err != nil {
				return err
			}
			b = bytes.ReplaceAll(b, []byte(homeToken), []byte(dst))
			return os.WriteFile(out, b, 0o600) //nolint:gosec // G703: destination is under t.TempDir()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// errNotOnPath is what the fake LookPath returns for unknown names.
var errNotOnPath = errors.New("not on PATH")

// testOptions returns Options for home with a fake runner, an empty
// environment, a LookPath that finds only npx, and a codex binary path that
// is unique to the test (shared.ToolVersion memoises per path).
func testOptions(t *testing.T, home string, run execx.Runner) shared.Options {
	t.Helper()
	return shared.Options{
		Home:   home,
		Binary: filepath.Join(t.TempDir(), "codex"),
		Getenv: func(string) string { return "" },
		Runner: run,
		LookPath: func(name string) (string, error) {
			if name == "npx" {
				return "/fake/bin/npx", nil
			}
			return "", errNotOnPath
		},
	}
}

// newTestAdapter copies the fixture home and builds an adapter over it.
func newTestAdapter(t *testing.T) (*Adapter, string, *execxtest.Fake) {
	t.Helper()
	home := copyHome(t)
	run := &execxtest.Fake{}
	return New(testOptions(t, home, run)), home, run
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: a test file under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func configFile(home string) string { return filepath.Join(home, ".codex", "config.toml") }

func TestCodex_Info_Detected(t *testing.T) {
	home := copyHome(t)
	run := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: "codex-cli 0.178.0-alpha.5\n"}}}}
	o := testOptions(t, home, run)
	a := New(o)
	if a.ID() != domain.Codex {
		t.Fatalf("ID = %q", a.ID())
	}
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.ID != domain.Codex || info.Name != "Codex" {
		t.Fatalf("info = %+v", info)
	}
	if want := filepath.Join(home, ".codex"); info.ConfigDir != want {
		t.Fatalf("ConfigDir = %q, want %q", info.ConfigDir, want)
	}
	if info.Binary != o.Binary || info.Version != "0.178.0-alpha.5" {
		t.Fatalf("Binary = %q, Version = %q", info.Binary, info.Version)
	}
	if calls := run.CallLog(); len(calls) != 1 || calls[0].Path != o.Binary || !slices.Equal(calls[0].Args, []string{"--version"}) {
		t.Fatalf("calls = %+v", calls)
	}

	cfg := configFile(home)
	listed := domain.Capability{Supported: true, Via: domain.ViaFile}
	assertCaps(t, info.Capabilities, map[domain.ResourceKind]map[domain.Action]domain.Capability{
		domain.KindMarketplace: {
			domain.ActList:   listed,
			domain.ActAdd:    shared.CLI("codex plugin marketplace add [--ref=<ref>] -- <source>"),
			domain.ActRemove: shared.CLI("codex plugin marketplace remove -- <name>"),
			domain.ActUpdate: shared.CLI("codex plugin marketplace upgrade -- <name>"),
		},
		domain.KindPlugin: {
			domain.ActList:    listed,
			domain.ActAdd:     shared.CLI("codex plugin add -- <id>"),
			domain.ActRemove:  shared.CLI("codex plugin remove -- <id>"),
			domain.ActEnable:  shared.File(cfg),
			domain.ActDisable: shared.File(cfg),
			domain.ActUpdate:  shared.CLI("codex plugin marketplace upgrade -- <marketplace> (Git marketplaces only) && codex plugin add -- <id>"),
		},
		domain.KindSkill: shared.SkillCaps(filepath.Join(home, ".codex", "skills")),
		domain.KindMCP: {
			domain.ActList:    listed,
			domain.ActView:    listed,
			domain.ActAdd:     shared.File(cfg),
			domain.ActEdit:    shared.File(cfg),
			domain.ActRemove:  shared.CLI("codex mcp remove -- <name>"),
			domain.ActEnable:  shared.File(cfg),
			domain.ActDisable: shared.File(cfg),
		},
	})
	if a.Marketplaces() == nil || a.Plugins() == nil || a.Skills() == nil || a.MCP() == nil || a.Updates() == nil {
		t.Fatal("an accessor returned nil")
	}
}

// assertCaps checks caps against want and that nothing else is supported.
func assertCaps(t *testing.T, caps domain.Capabilities, want map[domain.ResourceKind]map[domain.Action]domain.Capability) {
	t.Helper()
	for kind, actions := range want {
		for act, c := range actions {
			if got := caps.Get(kind, act); got != c {
				t.Errorf("%s %s = %+v, want %+v", kind, act, got, c)
			}
		}
	}
	for _, kind := range []domain.ResourceKind{domain.KindMarketplace, domain.KindPlugin, domain.KindSkill, domain.KindMCP} {
		for act := range caps[kind] {
			if _, ok := want[kind][act]; !ok && caps.Supports(kind, act) {
				t.Errorf("unexpected supported capability %s %s", kind, act)
			}
		}
	}
}

func TestCodex_Info_DetectedByConfigDirOnly(t *testing.T) {
	o := testOptions(t, copyHome(t), &execxtest.Fake{})
	o.Binary = ""
	a := New(o)
	a.known = nil
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Binary != "" || info.Version != "" {
		t.Fatalf("info = %+v, want detected by its config dir, without a binary", info)
	}
}

func TestCodex_Info_NotDetected(t *testing.T) {
	o := testOptions(t, t.TempDir(), &execxtest.Fake{})
	o.Binary = ""
	a := New(o)
	a.known = nil
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Detected {
		t.Fatalf("info = %+v, want not detected", info)
	}
}

// Codex is not on PATH on macOS; it ships inside ChatGPT.app.
func TestCodex_Info_KnownBinaryLocation(t *testing.T) {
	if want := "/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"; !slices.Equal(New(shared.Options{}).known, []string{want}) {
		t.Fatalf("known = %q, want [%s]", New(shared.Options{}).known, want)
	}
	home := t.TempDir()
	bin := filepath.Join(home, "ChatGPT.app", "codex")
	writeFile(t, bin, "#!/bin/sh\n")
	if err := os.Chmod(bin, 0o700); err != nil { //nolint:gosec // G302: the fake binary must be executable
		t.Fatal(err)
	}
	o := testOptions(t, home, &execxtest.Fake{})
	o.Binary = ""
	a := New(o)
	a.known = []string{bin}
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Binary != bin || !info.Detected {
		t.Fatalf("info = %+v, want binary %s", info, bin)
	}
}

func TestCodex_Paths(t *testing.T) {
	home := "/home/u"
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "CODEX_HOME" {
				return v
			}
			return ""
		}
	}
	// With an override, the CLI must be told the same directory, or it would
	// change the profile in CODEX_HOME or ~/.codex instead.
	tests := []struct {
		name              string
		configDir, envDir string
		wantDir           string
		wantEnv           []string
	}{
		{"default", "", "", "/home/u/.codex", nil},
		{"env", "", "/cfg/codex", "/cfg/codex", nil},
		{"override", "/opt/codex", "", "/opt/codex", []string{"CODEX_HOME=/opt/codex"}},
		{"override wins over env", "/opt/codex", "/cfg/codex", "/opt/codex", []string{"CODEX_HOME=/opt/codex"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := New(shared.Options{Home: home, ConfigDir: tt.configDir, Getenv: env(tt.envDir)})
			if a.configDir != tt.wantDir {
				t.Fatalf("configDir = %q, want %q", a.configDir, tt.wantDir)
			}
			if !slices.Equal(a.o.Env, tt.wantEnv) {
				t.Fatalf("CLI env = %q, want %q", a.o.Env, tt.wantEnv)
			}
		})
	}
}

// The caller's Env is extended, never written through: with spare capacity
// an append would otherwise land in the caller's backing array.
func TestCodex_Paths_OverrideClonesCallerEnv(t *testing.T) {
	callerEnv := make([]string, 1, 4)
	callerEnv[0] = "FOO=bar"
	a := New(shared.Options{Home: "/home/u", ConfigDir: "/opt/codex", Env: callerEnv})
	if want := []string{"FOO=bar", "CODEX_HOME=/opt/codex"}; !slices.Equal(a.o.Env, want) {
		t.Fatalf("CLI env = %q, want %q", a.o.Env, want)
	}
	if &a.o.Env[0] == &callerEnv[0] {
		t.Fatal("the CLI env shares the caller's backing array")
	}
	if len(callerEnv) != 1 || callerEnv[0] != "FOO=bar" {
		t.Fatalf("caller's Env changed: %q", callerEnv)
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"codex-cli 0.178.0-alpha.5\n": "0.178.0-alpha.5",
		"codex-cli v0.180.0":          "0.180.0",
		"0.178.0":                     "0.178.0",
		"":                            "",
	} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}
