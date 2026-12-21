package claudecode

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
// because Claude Code records absolute paths (installLocation, installPath).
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
// environment, a LookPath that finds only npx, and a claude binary path that
// is unique to the test (shared.ToolVersion memoises per path).
func testOptions(t *testing.T, home string, run execx.Runner) shared.Options {
	t.Helper()
	return shared.Options{
		Home:   home,
		Binary: filepath.Join(t.TempDir(), "claude"),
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

func TestClaude_Info_Detected(t *testing.T) {
	home := copyHome(t)
	run := &execxtest.Fake{Responses: []execxtest.FakeResponse{
		{Result: execx.Result{Stdout: "2.1.348 (Claude Code)\n"}},
	}}
	o := testOptions(t, home, run)
	a := New(o)
	if a.ID() != domain.ClaudeCode {
		t.Fatalf("ID = %q", a.ID())
	}
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.ID != domain.ClaudeCode || info.Name != "Claude Code" {
		t.Fatalf("info = %+v", info)
	}
	if want := filepath.Join(home, ".claude"); info.ConfigDir != want {
		t.Fatalf("ConfigDir = %q, want %q", info.ConfigDir, want)
	}
	if info.Binary != o.Binary || info.Version != "2.1.348" {
		t.Fatalf("Binary = %q, Version = %q", info.Binary, info.Version)
	}
	if calls := run.CallLog(); len(calls) != 1 || calls[0].Path != o.Binary || len(calls[0].Args) != 1 || calls[0].Args[0] != "--version" {
		t.Fatalf("calls = %+v", calls)
	}

	caps := info.Capabilities
	skillsDir := filepath.Join(home, ".claude", "skills")
	want := map[domain.ResourceKind]map[domain.Action]domain.Capability{
		domain.KindMarketplace: {
			domain.ActList:   {Supported: true, Via: domain.ViaFile},
			domain.ActAdd:    shared.CLI("claude plugin marketplace add --scope user -- <source>[#<ref>]"),
			domain.ActRemove: shared.CLI("claude plugin marketplace remove --scope user -- <name>"),
			domain.ActUpdate: shared.CLI("claude plugin marketplace update -- <name>"),
			domain.ActEdit: {
				Supported: true, Via: domain.ViaCLI,
				Command: "claude plugin marketplace add --scope user -- <source>[#<ref>]",
				File:    filepath.Join(home, ".claude", "settings.json"),
			},
		},
		domain.KindPlugin: {
			domain.ActList:    {Supported: true, Via: domain.ViaFile},
			domain.ActAdd:     shared.CLI("claude plugin install --scope user -- <id>"),
			domain.ActRemove:  shared.CLI("claude plugin uninstall --scope user -- <id>"),
			domain.ActEnable:  shared.CLI("claude plugin enable --scope user -- <id>"),
			domain.ActDisable: shared.CLI("claude plugin disable --scope user -- <id>"),
			domain.ActUpdate:  shared.CLI("claude plugin marketplace update -- <marketplace> && claude plugin update --scope user -- <id>"),
		},
		domain.KindSkill: shared.SkillCaps(skillsDir),
		domain.KindMCP: {
			domain.ActList:   {Supported: true, Via: domain.ViaFile},
			domain.ActView:   {Supported: true, Via: domain.ViaFile},
			domain.ActAdd:    shared.CLI("claude mcp add-json --scope user -- <name> -"),
			domain.ActEdit:   shared.CLI("claude mcp remove --scope user -- <name> && claude mcp add-json --scope user -- <name> -"),
			domain.ActRemove: shared.CLI("claude mcp remove --scope user -- <name>"),
		},
	}
	for kind, actions := range want {
		for act, c := range actions {
			if got := caps.Get(kind, act); got != c {
				t.Errorf("%s %s = %+v, want %+v", kind, act, got, c)
			}
		}
	}
	for _, act := range []domain.Action{domain.ActEnable, domain.ActDisable} {
		if caps.Supports(domain.KindMCP, act) {
			t.Errorf("mcp %s is supported; Claude Code has no MCP enabled flag", act)
		}
	}
	for _, kind := range []domain.ResourceKind{domain.KindMarketplace, domain.KindPlugin, domain.KindSkill, domain.KindMCP} {
		for act := range caps[kind] {
			if _, ok := want[kind][act]; !ok && caps.Supports(kind, act) {
				t.Errorf("unexpected supported capability %s %s", kind, act)
			}
		}
	}
	if a.Marketplaces() == nil || a.Plugins() == nil || a.Skills() == nil || a.MCP() == nil || a.Updates() == nil {
		t.Fatal("an accessor returned nil")
	}
}

func TestClaude_Info_DetectedByConfigDirOnly(t *testing.T) {
	home := copyHome(t)
	o := testOptions(t, home, &execxtest.Fake{})
	o.Binary = ""
	info, err := New(o).Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Binary != "" || info.Version != "" {
		t.Fatalf("info = %+v, want detected by its config dir, without a binary", info)
	}
}

func TestClaude_Info_NotDetected(t *testing.T) {
	o := testOptions(t, t.TempDir(), &execxtest.Fake{})
	o.Binary = ""
	info, err := New(o).Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Detected {
		t.Fatalf("info = %+v, want not detected", info)
	}
}

func TestClaude_Info_KnownBinaryLocation(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin", "claude")
	writeFile(t, bin, "#!/bin/sh\n")
	if err := os.Chmod(bin, 0o700); err != nil { //nolint:gosec // G302: the fake binary must be executable
		t.Fatal(err)
	}
	o := testOptions(t, home, &execxtest.Fake{})
	o.Binary = ""
	info, err := New(o).Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Binary != bin || !info.Detected {
		t.Fatalf("info = %+v, want binary %s", info, bin)
	}
}

func TestClaude_Paths(t *testing.T) {
	home := "/home/u"
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "CLAUDE_CONFIG_DIR" {
				return v
			}
			return ""
		}
	}
	// With an override, the CLI must be told the same directory, or it
	// would change the profile in CLAUDE_CONFIG_DIR or ~/.claude instead.
	tests := []struct {
		name              string
		configDir, envDir string
		wantDir, wantJSON string
		wantEnv           []string
	}{
		{"default", "", "", "/home/u/.claude", "/home/u/.claude.json", nil},
		{"env", "", "/cfg/claude", "/cfg/claude", "/cfg/claude/.claude.json", nil},
		{"override", "/opt/claude", "", "/opt/claude", "/opt/claude/.claude.json", []string{"CLAUDE_CONFIG_DIR=/opt/claude"}},
		{"override wins over env", "/opt/claude", "/cfg/claude", "/opt/claude", "/opt/claude/.claude.json", []string{"CLAUDE_CONFIG_DIR=/opt/claude"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := New(shared.Options{Home: home, ConfigDir: tt.configDir, Getenv: env(tt.envDir)})
			if a.configDir != tt.wantDir || a.claudeJSON != tt.wantJSON {
				t.Fatalf("configDir = %q, claudeJSON = %q, want %q, %q", a.configDir, a.claudeJSON, tt.wantDir, tt.wantJSON)
			}
			if !slices.Equal(a.o.Env, tt.wantEnv) {
				t.Fatalf("CLI env = %q, want %q", a.o.Env, tt.wantEnv)
			}
		})
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"2.1.348 (Claude Code)": "2.1.348",
		"2.1.348":               "2.1.348",
		"":                      "",
	} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}
