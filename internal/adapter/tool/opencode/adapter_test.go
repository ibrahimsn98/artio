package opencode

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
)

var _ port.ToolAdapter = (*Adapter)(nil)

// Fixture homes: home holds a V1 config (opencode.jsonc with a "plugin"
// array and flat "mcp"), home-v2 a V2 one (opencode.json with "plugins" and
// "mcp.servers").
const (
	homeV1 = "home"
	homeV2 = "home-v2"
)

// copyHome copies testdata/<fixture> into a fresh temp dir, recreating
// symlinks as symlinks, and returns the new home.
func copyHome(t *testing.T, fixture string) string {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join("testdata", fixture)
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
// environment, a LookPath that finds only npx, and an opencode binary path
// that is unique to the test (shared.ToolVersion memoises per path). The
// fake binary prints nothing, so its version is unknown.
func testOptions(t *testing.T, home string, run execx.Runner) shared.Options {
	t.Helper()
	return shared.Options{
		Home:   home,
		Binary: filepath.Join(t.TempDir(), "opencode"),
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

// newTestAdapter copies a fixture home and builds an adapter over it.
func newTestAdapter(t *testing.T, fixture string) (*Adapter, string, *execxtest.Fake) {
	t.Helper()
	home := copyHome(t, fixture)
	run := &execxtest.Fake{}
	return New(testOptions(t, home, run)), home, run
}

func configDir(home string) string { return filepath.Join(home, ".config", "opencode") }

// v1File and v2File are the fixtures' config files.
func v1File(home string) string { return filepath.Join(configDir(home), "opencode.jsonc") }
func v2File(home string) string { return filepath.Join(configDir(home), "opencode.json") }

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

func ptr(b bool) *bool { return &b }

func TestOpenCode_Info_Detected(t *testing.T) {
	home := copyHome(t, homeV1)
	run := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: "opencode 1.19.0\n"}}}}
	o := testOptions(t, home, run)
	a := New(o)
	if a.ID() != domain.OpenCode {
		t.Fatalf("ID = %q", a.ID())
	}
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.ID != domain.OpenCode || info.Name != "OpenCode" {
		t.Fatalf("info = %+v", info)
	}
	if info.ConfigDir != configDir(home) {
		t.Fatalf("ConfigDir = %q, want %q", info.ConfigDir, configDir(home))
	}
	if info.Binary != o.Binary || info.Version != "1.19.0" {
		t.Fatalf("Binary = %q, Version = %q", info.Binary, info.Version)
	}
	if calls := run.CallLog(); len(calls) != 1 || calls[0].Path != o.Binary || len(calls[0].Args) != 1 || calls[0].Args[0] != "--version" {
		t.Fatalf("calls = %+v", calls)
	}

	cfg := shared.File(v1File(home))
	listed := domain.Capability{Supported: true, Via: domain.ViaFile}
	assertCaps(t, info.Capabilities, map[domain.ResourceKind]map[domain.Action]domain.Capability{
		domain.KindPlugin: {
			domain.ActList:   listed,
			domain.ActAdd:    cfg,
			domain.ActRemove: cfg,
			domain.ActUpdate: cfg,
		},
		domain.KindSkill: shared.SkillCaps(filepath.Join(configDir(home), "skills")),
		domain.KindMCP: {
			domain.ActList:    listed,
			domain.ActView:    listed,
			domain.ActAdd:     cfg,
			domain.ActEdit:    cfg,
			domain.ActRemove:  cfg,
			domain.ActEnable:  cfg,
			domain.ActDisable: cfg,
		},
	})
	for _, act := range []domain.Action{domain.ActEnable, domain.ActDisable} {
		if info.Capabilities.Supports(domain.KindPlugin, act) {
			t.Errorf("plugin %s is supported; OpenCode has no plugin enabled flag", act)
		}
	}
	if a.Plugins() == nil || a.Skills() == nil || a.MCP() == nil || a.Updates() == nil {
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

// OpenCode has no marketplaces: the accessor is nil and no marketplace
// action is supported.
func TestOpenCode_NoMarketplaces(t *testing.T) {
	a, _, _ := newTestAdapter(t, homeV1)
	if a.Marketplaces() != nil {
		t.Fatalf("Marketplaces() = %v, want nil", a.Marketplaces())
	}
	info, err := a.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for act, c := range info.Capabilities[domain.KindMarketplace] {
		if c.Supported {
			t.Errorf("marketplace %s is supported", act)
		}
	}
	catalog, err := a.Plugins().Catalog(context.Background())
	if err != nil || len(catalog) != 0 {
		t.Fatalf("Catalog = %+v, %v; want empty", catalog, err)
	}
}

// With no config file yet, edits create opencode.json, and the capabilities
// name it.
func TestOpenCode_Info_CapabilitiesNameNewFile(t *testing.T) {
	home := t.TempDir()
	info, err := New(testOptions(t, home, &execxtest.Fake{})).Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := info.Capabilities.Get(domain.KindMCP, domain.ActAdd), shared.File(v2File(home)); got != want {
		t.Fatalf("mcp add = %+v, want %+v", got, want)
	}
}

func TestOpenCode_Info_DetectedByConfigDirOnly(t *testing.T) {
	o := testOptions(t, copyHome(t, homeV1), &execxtest.Fake{})
	o.Binary = ""
	info, err := New(o).Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Detected || info.Binary != "" || info.Version != "" {
		t.Fatalf("info = %+v, want detected by its config dir, without a binary", info)
	}
}

func TestOpenCode_Info_NotDetected(t *testing.T) {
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

func TestOpenCode_Info_KnownBinaryLocations(t *testing.T) {
	for _, rel := range []string{filepath.Join(".opencode", "bin"), filepath.Join(".local", "bin")} {
		t.Run(rel, func(t *testing.T) {
			home := t.TempDir()
			bin := filepath.Join(home, rel, "opencode")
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

func TestOpenCode_ConfigDir(t *testing.T) {
	for _, tt := range []struct {
		name     string
		override string
		env      map[string]string
		want     func(home string) string
	}{
		{"default", "", nil, configDir},
		{"override", "/srv/oc", map[string]string{"XDG_CONFIG_HOME": "/xdg"}, func(string) string { return "/srv/oc" }},
		{"xdg", "", map[string]string{"XDG_CONFIG_HOME": "/xdg"}, func(string) string { return "/xdg/opencode" }},
		// XDG base directories must be absolute; a relative one is ignored.
		{"relative xdg", "", map[string]string{"XDG_CONFIG_HOME": "rel/cfg"}, configDir},
		// OPENCODE_CONFIG_DIR adds a config layer on top of the global
		// directory; it does not move it.
		{"opencode config dir is not the global dir", "", map[string]string{"OPENCODE_CONFIG_DIR": "/overlay"}, configDir},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			o := testOptions(t, home, &execxtest.Fake{})
			o.ConfigDir = tt.override
			o.Getenv = func(k string) string { return tt.env[k] }
			info, err := New(o).Info(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if want := tt.want(home); info.ConfigDir != want {
				t.Fatalf("ConfigDir = %q, want %q", info.ConfigDir, want)
			}
		})
	}
}

func TestOpenCode_ConfigDir_NilGetenv(t *testing.T) {
	home := t.TempDir()
	o := testOptions(t, home, &execxtest.Fake{})
	o.Getenv = nil
	info, err := New(o).Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.ConfigDir != configDir(home) {
		t.Fatalf("ConfigDir = %q", info.ConfigDir)
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"opencode 1.19.0\n":     "1.19.0",
		"1.19.0":                "1.19.0",
		"v2.0.3":                "2.0.3",
		"opencode/2.1.0-beta.2": "2.1.0-beta.2",
		"0.15.8 (abc123)":       "0.15.8",
		"opencode dev":          "",
		"":                      "",
	} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}
