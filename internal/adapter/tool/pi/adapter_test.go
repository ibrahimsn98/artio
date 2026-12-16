package pi

import (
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

// copyHome copies testdata/home into a fresh temp dir and returns it.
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
// environment, a LookPath that finds nothing, and a pi binary path that is
// unique to the test (shared.ToolVersion memoises per path).
func testOptions(t *testing.T, home string, run execx.Runner) shared.Options {
	t.Helper()
	return shared.Options{
		Home:     home,
		Binary:   filepath.Join(t.TempDir(), "pi"),
		Getenv:   func(string) string { return "" },
		Runner:   run,
		LookPath: func(string) (string, error) { return "", errNotOnPath },
	}
}

// newTestAdapter copies the fixture home and builds an adapter over it.
func newTestAdapter(t *testing.T) (*Adapter, string, *execxtest.Fake) {
	t.Helper()
	home := copyHome(t)
	run := &execxtest.Fake{}
	return New(testOptions(t, home, run)), home, run
}

func agentDir(home string) string { return filepath.Join(home, ".pi", "agent") }

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: a test file under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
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

func ptr(b bool) *bool { return &b }

func TestPi_Info_Detected(t *testing.T) {
	home := copyHome(t)
	run := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: "pi 0.7.2\n"}}}}
	o := testOptions(t, home, run)
	a := New(o)
	if a.ID() != domain.Pi {
		t.Fatalf("ID = %q", a.ID())
	}
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.ID != domain.Pi || info.Name != "Pi" {
		t.Fatalf("info = %+v", info)
	}
	if info.ConfigDir != agentDir(home) {
		t.Fatalf("ConfigDir = %q", info.ConfigDir)
	}
	if info.Binary != o.Binary || info.Version != "0.7.2" {
		t.Fatalf("Binary = %q, Version = %q", info.Binary, info.Version)
	}
	if calls := run.CallLog(); len(calls) != 1 || !slices.Equal(calls[0].Args, []string{"--version"}) {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestPi_Capabilities(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	mcp := filepath.Join(agentDir(home), "mcp.json")
	listed := domain.Capability{Supported: true, Via: domain.ViaFile}
	want := map[domain.ResourceKind]map[domain.Action]domain.Capability{
		domain.KindPlugin: {
			domain.ActList:   listed,
			domain.ActAdd:    shared.CLI("pi install <source>"),
			domain.ActRemove: shared.CLI("pi remove <source>"),
			domain.ActUpdate: shared.CLI("pi update <source>"),
		},
		domain.KindSkill: shared.SkillCaps(filepath.Join(agentDir(home), "skills")),
		domain.KindMCP: {
			domain.ActList:    listed,
			domain.ActView:    listed,
			domain.ActAdd:     shared.File(mcp),
			domain.ActEdit:    shared.File(mcp),
			domain.ActEnable:  shared.File(mcp),
			domain.ActDisable: shared.File(mcp),
			domain.ActRemove:  shared.CLI("pi mcp remove <name>"),
		},
	}
	for kind, actions := range want {
		for act, c := range actions {
			if got := info.Capabilities.Get(kind, act); got != c {
				t.Errorf("%s %s = %+v, want %+v", kind, act, got, c)
			}
		}
	}
	for _, kind := range []domain.ResourceKind{domain.KindMarketplace, domain.KindPlugin, domain.KindSkill, domain.KindMCP} {
		for act := range info.Capabilities[kind] {
			if _, ok := want[kind][act]; !ok && info.Capabilities.Supports(kind, act) {
				t.Errorf("unexpected supported capability %s %s", kind, act)
			}
		}
	}
	for _, act := range []domain.Action{domain.ActEnable, domain.ActDisable} {
		if info.Capabilities.Supports(domain.KindPlugin, act) {
			t.Errorf("plugin %s is supported; Pi packages have no enabled flag", act)
		}
	}
}

// Pi has no marketplaces, but it does have MCP.
func TestPi_NoMarketplaces(t *testing.T) {
	a, _, _ := newTestAdapter(t)
	if a.Marketplaces() != nil {
		t.Fatal("Marketplaces() is not nil")
	}
	if a.MCP() == nil || a.Plugins() == nil || a.Skills() == nil || a.Updates() == nil {
		t.Fatal("an accessor returned nil")
	}
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Capabilities.Supports(domain.KindMCP, domain.ActList) {
		t.Fatal("MCP list is not supported")
	}
	if info.Capabilities.Supports(domain.KindMarketplace, domain.ActList) {
		t.Fatal("marketplace list is supported")
	}
}

func TestPi_ConfigDirResolution(t *testing.T) {
	home := t.TempDir()
	envDir := filepath.Join(t.TempDir(), "env-agent")
	ovr := filepath.Join(t.TempDir(), "ovr-agent")

	// Default.
	if a := New(testOptions(t, home, &execxtest.Fake{})); a.configDir != agentDir(home) {
		t.Fatalf("default configDir = %q", a.configDir)
	}
	// Environment.
	o := testOptions(t, home, &execxtest.Fake{})
	o.Getenv = func(k string) string {
		if k == "PI_CODING_AGENT_DIR" {
			return envDir
		}
		return ""
	}
	if a := New(o); a.configDir != envDir {
		t.Fatalf("env configDir = %q", a.configDir)
	}
	// Override wins over the environment.
	o.ConfigDir = ovr
	if a := New(o); a.configDir != ovr {
		t.Fatalf("override configDir = %q", a.configDir)
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"0.7.2\n":           "0.7.2",
		"pi 0.7.2":          "0.7.2",
		"pi/1.2.3-beta.1":   "1.2.3-beta.1",
		"pi version v2.0.1": "2.0.1",
		"":                  "",
		"no version":        "",
	} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPi_Info_KnownBinaryLocations(t *testing.T) {
	for _, rel := range []string{filepath.Join(".local", "bin"), filepath.Join(".bun", "bin")} {
		t.Run(rel, func(t *testing.T) {
			home := t.TempDir()
			bin := filepath.Join(home, rel, "pi")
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
		})
	}
}

func TestPi_Info_NotDetected(t *testing.T) {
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
