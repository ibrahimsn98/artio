package opencode

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

var errUnreachable = errors.New("fake remote: host unreachable")

// fakeRemote is a concurrency-safe shared.Remote: NPMLatest answers from npm
// (package name to version) and LsRemote from heads ("url#ref"); anything
// else fails.
type fakeRemote struct {
	mu    sync.Mutex
	npm   map[string]string
	heads map[string]string
	calls []string
}

func (f *fakeRemote) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeRemote) LsRemote(_ context.Context, url, ref string) (string, error) {
	f.record("ls " + url + "#" + ref)
	if sha, ok := f.heads[url+"#"+ref]; ok {
		return sha, nil
	}
	return "", errUnreachable
}

func (f *fakeRemote) FetchFile(_ context.Context, url, ref, _, path string) ([]byte, string, error) {
	f.record("fetch " + url + "#" + ref + "#" + path)
	return nil, "", errUnreachable
}

func (f *fakeRemote) FetchFiles(_ context.Context, url, ref string, paths []string) (map[string][]byte, string, error) {
	f.record("fetchfiles " + url + "#" + ref + "#" + strings.Join(paths, ","))
	return nil, "", errUnreachable
}

func (f *fakeRemote) ListTree(_ context.Context, url, ref string, dirs []string) (map[string]string, error) {
	f.record("listtree " + url + "#" + ref + "#" + strings.Join(dirs, ","))
	return nil, errUnreachable
}

func (f *fakeRemote) HTTPGet(_ context.Context, url string) ([]byte, error) {
	f.record("get " + url)
	return nil, errUnreachable
}

func (f *fakeRemote) NPMLatest(_ context.Context, pkg string) (string, error) {
	f.record("npm " + pkg)
	if v, ok := f.npm[pkg]; ok {
		return v, nil
	}
	return "", errUnreachable
}

// callLog returns the calls so far, sorted.
func (f *fakeRemote) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.calls)
	slices.Sort(out)
	return out
}

// remoteAdapter copies a fixture home and builds an adapter whose Remote
// answers npm and heads.
func remoteAdapter(t *testing.T, fixture string, npm, heads map[string]string) (*Adapter, string, *fakeRemote, *execxtest.Fake) {
	t.Helper()
	home := copyHome(t, fixture)
	rem := &fakeRemote{npm: npm, heads: heads}
	run := &execxtest.Fake{}
	o := testOptions(t, home, run)
	o.Remote = rem
	return New(o), home, rem, run
}

// versionAdapter builds an adapter over home whose opencode binary reports
// version (none when bin is false).
func versionAdapter(t *testing.T, home string, bin bool, version string) (*Adapter, *execxtest.Fake) {
	t.Helper()
	run := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: version}}}}
	o := testOptions(t, home, run)
	if !bin {
		o.Binary = ""
	}
	return New(o), run
}

// rawAt decodes the value at the pointer tokens of the config file p.
func rawAt(t *testing.T, p string, toks ...string) any {
	t.Helper()
	d, err := jsonedit.Parse([]byte(readFile(t, p)))
	if err != nil {
		t.Fatal(err)
	}
	var v any
	ok, err := d.Get(jsonedit.Pointer(toks...), &v)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return nil
	}
	return v
}

func assertNoBackup(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p + ".artio.bak"); !os.IsNotExist(err) {
		t.Errorf("backup written: %v", err)
	}
}

// assertFileEdit checks the result of a direct config edit: it names the
// file, asks for a restart, and runs and prints nothing.
func assertFileEdit(t *testing.T, res domain.OpResult, p string, run *execxtest.Fake) {
	t.Helper()
	if res.File != p || !res.RestartHint || len(res.Commands) != 0 || res.Output != "" {
		t.Errorf("result = %+v, want File %s, a restart hint, no commands and no output", res, p)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Errorf("ran %+v; OpenCode changes are file edits", calls)
	}
}

func assertGolden(t *testing.T, got, golden string) {
	t.Helper()
	want := readFile(t, filepath.Join("testdata", golden))
	if got != want {
		t.Fatalf("file differs from testdata/%s\ngot:\n%s\nwant:\n%s", golden, got, want)
	}
}

func newServer(name string) domain.MCPServer {
	return domain.MCPServer{
		Name: name, Transport: domain.TransportStdio, Command: "npx",
		Args: []string{"-y", "new-server"},
		Env:  map[string]string{"NEW_TOKEN": "s3cret-value"},
	}
}

func remoteServer(name string) domain.MCPServer {
	return domain.MCPServer{
		Name: name, Transport: domain.TransportHTTP, URL: "https://new.example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer s3cret-header"},
		Enabled: ptr(false),
	}
}

// Installing appends to the V1 "plugin" array of opencode.jsonc. The array
// is rewritten; the comments, key order and bytes around it are not.
func TestOpenCode_PluginInstall_Golden(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV1)
	p := v1File(home)
	orig := readFile(t, p)
	res, err := a.Plugins().Install(context.Background(), "opencode-new")
	if err != nil {
		t.Fatal(err)
	}
	got := readFile(t, p)
	assertGolden(t, got, "plugin_install_v1.golden")
	for _, c := range []string{"// npm plugins OpenCode installs at startup", "// a local server started by OpenCode"} {
		if !strings.Contains(got, c) {
			t.Errorf("comment %q lost", c)
		}
	}
	if bak := readFile(t, p+".artio.bak"); bak != orig {
		t.Errorf(".artio.bak = %q, want the original file", bak)
	}
	assertFileEdit(t, res, p, run)
	if _, err := os.Stat(v2File(home)); !os.IsNotExist(err) {
		t.Errorf("opencode.json was created beside opencode.jsonc: %v", err)
	}
	if !slices.ContainsFunc(listPlugins(t, a), func(p domain.Plugin) bool { return p.ID == "opencode-new" }) {
		t.Error("the installed plugin is not listed")
	}
}

// Installing appends to the V2 "plugins" array: the object entry keeps its
// key order and options, and the local and filter entries stay where they
// are.
func TestOpenCode_PluginInstall_V2Golden(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV2)
	res, err := a.Plugins().Install(context.Background(), "opencode-new")
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, readFile(t, v2File(home)), "plugin_install_v2.golden")
	assertFileEdit(t, res, v2File(home), run)
}

func TestOpenCode_PluginInstall_Rejections(t *testing.T) {
	for _, tt := range []struct {
		name, fixture, id string
		want              error
	}{
		{"empty", homeV1, "", domain.ErrInvalidArgument},
		{"option-like", homeV1, "-x", domain.ErrInvalidArgument},
		{"filter all", homeV2, "*", domain.ErrInvalidArgument},
		{"filter glob", homeV2, "opencode-*", domain.ErrInvalidArgument},
		{"space", homeV1, "a b", domain.ErrInvalidArgument},
		{"tab", homeV1, "a\tb", domain.ErrInvalidArgument},
		{"newline", homeV1, "a\nb", domain.ErrInvalidArgument},
		{"nul", homeV1, "a\x00b", domain.ErrInvalidArgument},
		{"invalid utf-8", homeV1, "a\xffb", domain.ErrInvalidArgument},
		{"relative path", homeV2, "./mine.ts", domain.ErrInvalidArgument},
		{"file url", homeV2, "file:///srv/mine.ts", domain.ErrInvalidArgument},
		{"absolute path", homeV1, "/srv/mine.ts", domain.ErrInvalidArgument},
		{"duplicate", homeV1, "opencode-foo", domain.ErrConflict},
		{"same package pinned", homeV1, "opencode-foo@1.0.0", domain.ErrConflict},
		{"same scoped package unpinned", homeV1, "@scope/bar", domain.ErrConflict},
		{"same package as an object entry", homeV2, "@acme/opencode-plugin@2.0.0", domain.ErrConflict},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t, tt.fixture)
			p := v1File(home)
			if tt.fixture == homeV2 {
				p = v2File(home)
			}
			orig := readFile(t, p)
			if _, err := a.Plugins().Install(context.Background(), tt.id); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if readFile(t, p) != orig {
				t.Error("file changed")
			}
			assertNoBackup(t, p)
		})
	}
}

// Without a config file, installing creates opencode.json in the shape of
// the installed OpenCode: V1 below major version 2, else V2 (also with no
// binary, or an unknown version).
func TestOpenCode_PluginInstall_NewFileShapeByVersion(t *testing.T) {
	const v1 = "{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"plugin\": [\n    \"opencode-new\"\n  ]\n}\n"
	const v2 = "{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"plugins\": [\n    \"opencode-new\"\n  ]\n}\n"
	for _, tt := range []struct {
		name    string
		bin     bool
		version string
		want    string
	}{
		{"no binary", false, "", v2},
		{"v2", true, "opencode 2.1.0\n", v2},
		{"v1", true, "1.19.0\n", v1},
		{"v0", true, "0.15.8\n", v1},
		{"unknown version", true, "", v2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			a, run := versionAdapter(t, home, tt.bin, tt.version)
			res, err := a.Plugins().Install(context.Background(), "opencode-new")
			if err != nil {
				t.Fatal(err)
			}
			p := v2File(home)
			if got := readFile(t, p); got != tt.want {
				t.Fatalf("opencode.json =\n%s\nwant\n%s", got, tt.want)
			}
			if res.File != p {
				t.Errorf("File = %q, want %q", res.File, p)
			}
			assertNoBackup(t, p)
			for _, c := range run.CallLog() {
				if !slices.Equal(c.Args, []string{"--version"}) {
					t.Errorf("ran %+v; only the version probe may run", c)
				}
			}
			if got := listPlugins(t, a); len(got) != 1 || got[0].ID != "opencode-new" {
				t.Fatalf("plugins = %+v", got)
			}
		})
	}
}

// An existing config file with no shape markers (no plugin or plugins key,
// and no mcp or an empty one) gets the shape a new file would: V1 below
// opencode 2, else V2 (also with no binary). A file with markers keeps its
// shape and never asks for the version (see assertFileEdit).
func TestOpenCode_PluginInstall_MarkerlessFileShapeByVersion(t *testing.T) {
	docs := []string{
		`{"$schema": "https://opencode.ai/config.json"}`,
		"{\n  // my settings\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"theme\": \"dark\",\n  \"mcp\": {}\n}\n",
		`{}`,
	}
	for _, tt := range []struct {
		name    string
		bin     bool
		version string
		key     string
	}{
		{"v2", true, "opencode 2.1.0\n", "plugins"},
		{"v1", true, "1.19.0\n", "plugin"},
		{"no binary", false, "", "plugins"},
	} {
		for i, doc := range docs {
			t.Run(fmt.Sprintf("%s/%d", tt.name, i), func(t *testing.T) {
				home := t.TempDir()
				a, run := versionAdapter(t, home, tt.bin, tt.version)
				p := v2File(home)
				writeFile(t, p, doc)
				res, err := a.Plugins().Install(context.Background(), "opencode-new")
				if err != nil {
					t.Fatal(err)
				}
				if res.File != p || !res.RestartHint {
					t.Errorf("res = %+v, want File %s and a restart hint", res, p)
				}
				other := map[string]string{"plugin": "plugins", "plugins": "plugin"}[tt.key]
				if got := rawAt(t, p, tt.key); !reflect.DeepEqual(got, []any{"opencode-new"}) {
					t.Fatalf("%s = %v in\n%s", tt.key, got, readFile(t, p))
				}
				if got := rawAt(t, p, other); got != nil {
					t.Fatalf("%s = %v, want none", other, got)
				}
				if got := rawAt(t, p, "$schema"); doc != `{}` && got != "https://opencode.ai/config.json" {
					t.Errorf("$schema = %v", got)
				}
				for _, c := range run.CallLog() {
					if !slices.Equal(c.Args, []string{"--version"}) {
						t.Errorf("ran %+v; only the version probe may run", c)
					}
				}
				// The file now has a marker: the next edit keeps its shape.
				if _, err := a.Plugins().Install(context.Background(), "opencode-two"); err != nil {
					t.Fatal(err)
				}
				if got := rawAt(t, p, tt.key); !reflect.DeepEqual(got, []any{"opencode-new", "opencode-two"}) {
					t.Fatalf("%s = %v", tt.key, got)
				}
			})
		}
	}
}

func TestOpenCode_PluginUninstall(t *testing.T) {
	ctx := context.Background()
	a, home, run := newTestAdapter(t, homeV1)
	res, err := a.Plugins().Uninstall(ctx, "opencode-foo")
	if err != nil {
		t.Fatal(err)
	}
	assertFileEdit(t, res, v1File(home), run)
	if got := rawAt(t, v1File(home), "plugin"); !reflect.DeepEqual(got, []any{"@scope/bar@1.2.0"}) {
		t.Fatalf("plugin = %v", got)
	}
	if !strings.Contains(readFile(t, v1File(home)), "// npm plugins OpenCode installs at startup") {
		t.Error("comment lost")
	}

	// A V2 object entry is removed by its package.
	a, home, _ = newTestAdapter(t, homeV2)
	if _, err := a.Plugins().Uninstall(ctx, "@acme/opencode-plugin@1.0.0"); err != nil {
		t.Fatal(err)
	}
	want := []any{"opencode-acme-plugin", "opencode-wakatime@2.0.1", "./plugins/local", "-opencode-unwanted"}
	if got := rawAt(t, v2File(home), "plugins"); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins = %v, want %v", got, want)
	}
}

func TestOpenCode_PluginUninstall_Rejections(t *testing.T) {
	for _, tt := range []struct {
		name, fixture, config, id string
		want                      error
	}{
		{"empty", homeV2, "", "", domain.ErrInvalidArgument},
		{"local path entry", homeV2, "", "./plugins/local", domain.ErrReadOnly},
		{"local plugin dir", homeV2, "", "pkgdir", domain.ErrReadOnly},
		{"local plugin file", homeV1, "", "local.ts", domain.ErrReadOnly},
		{"filter entry", homeV2, "", "-opencode-unwanted", domain.ErrNotFound},
		{"missing", homeV2, "", "nope", domain.ErrNotFound},
		{"by package name only", homeV1, "", "@scope/bar", domain.ErrNotFound},
		{"v1 tuple", homeV1, `{"plugin": [["./plugin/x.ts", {}], "opencode-foo"]}`, "./plugin/x.ts", domain.ErrReadOnly},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t, tt.fixture)
			p := v1File(home)
			if tt.fixture == homeV2 {
				p = v2File(home)
			}
			if tt.config != "" {
				writeFile(t, p, tt.config)
			}
			orig := readFile(t, p)
			if _, err := a.Plugins().Uninstall(context.Background(), tt.id); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if readFile(t, p) != orig {
				t.Error("file changed")
			}
			assertNoBackup(t, p)
		})
	}

	a := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := a.Plugins().Uninstall(context.Background(), "opencode-foo"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no config file: err = %v, want ErrNotFound", err)
	}
}

// A pinned plugin is re-pinned at npm's latest version.
func TestOpenCode_PluginUpdate_Pinned(t *testing.T) {
	a, home, rem, run := remoteAdapter(t, homeV1, map[string]string{"@scope/bar": "1.3.0"}, nil)
	res, err := a.Plugins().Update(context.Background(), "@scope/bar@1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	assertFileEdit(t, res, v1File(home), run)
	if got := rawAt(t, v1File(home), "plugin"); !reflect.DeepEqual(got, []any{"opencode-foo", "@scope/bar@1.3.0"}) {
		t.Fatalf("plugin = %v", got)
	}
	if want := []string{"npm @scope/bar"}; !slices.Equal(rem.callLog(), want) {
		t.Fatalf("remote calls = %q, want %q", rem.callLog(), want)
	}
	if !strings.Contains(readFile(t, v1File(home)), "// npm plugins OpenCode installs at startup") {
		t.Error("comment lost")
	}
}

// Updating a V2 object entry changes only its package; its options, and
// every other entry, stay as they are.
func TestOpenCode_PluginUpdate_V2ObjectKeepsOptions(t *testing.T) {
	a, home, _, _ := remoteAdapter(t, homeV2, map[string]string{"@acme/opencode-plugin": "1.1.0", "opencode-wakatime": "2.1.0"}, nil)
	ctx := context.Background()
	if _, err := a.Plugins().Update(ctx, "@acme/opencode-plugin@1.0.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Plugins().Update(ctx, "opencode-wakatime@2.0.1"); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, v2File(home))
	want := strings.NewReplacer(
		`"@acme/opencode-plugin@1.0.0"`, `"@acme/opencode-plugin@1.1.0"`,
		`"opencode-wakatime@2.0.1"`, `"opencode-wakatime@2.1.0"`,
	).Replace(readFile(t, filepath.Join("testdata", homeV2, ".config", "opencode", "opencode.json")))
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestOpenCode_PluginUpdate_UnpinnedNotSupported(t *testing.T) {
	for _, tt := range []struct{ fixture, id string }{{homeV1, "opencode-foo"}, {homeV2, "opencode-acme-plugin"}} {
		a, _, rem, _ := remoteAdapter(t, tt.fixture, map[string]string{"opencode-foo": "9.0.0", "opencode-acme-plugin": "9.0.0"}, nil)
		_, err := a.Plugins().Update(context.Background(), tt.id)
		if !errors.Is(err, domain.ErrNotSupported) || !strings.Contains(err.Error(), "unpinned plugins update when OpenCode starts") {
			t.Fatalf("%s: err = %v, want ErrNotSupported explaining OpenCode updates it", tt.id, err)
		}
		if calls := rem.callLog(); len(calls) != 0 {
			t.Fatalf("remote calls = %q", calls)
		}
	}
}

// A range or tag pin is updated by OpenCode itself.
func TestOpenCode_PluginUpdate_RangeOrTagNotSupported(t *testing.T) {
	ids := []string{"a@^1.2.0", "b@~1.2.0", "c@latest", "d@1.2", "e@1.x", "f@>=1.0.0", "g@next"}
	a, home, rem, _ := remoteAdapter(t, homeV1, nil, nil)
	writeFile(t, v1File(home), `{"plugin": ["a@^1.2.0", "b@~1.2.0", "c@latest", "d@1.2", "e@1.x", "f@>=1.0.0", "g@next"]}`)
	orig := readFile(t, v1File(home))
	for _, id := range ids {
		if _, err := a.Plugins().Update(context.Background(), id); !errors.Is(err, domain.ErrNotSupported) {
			t.Errorf("%s: err = %v, want ErrNotSupported", id, err)
		}
	}
	if calls := rem.callLog(); len(calls) != 0 {
		t.Fatalf("remote calls = %q", calls)
	}
	if readFile(t, v1File(home)) != orig {
		t.Error("file changed")
	}
}

func TestOpenCode_PluginUpdate_Failures(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name, id string
		npm      map[string]string
		want     error
	}{
		{"remote error", "@scope/bar@1.2.0", nil, errUnreachable},
		{"local plugin file", "local.ts", nil, domain.ErrReadOnly},
		{"missing", "nope@1.0.0", nil, domain.ErrNotFound},
		{"empty", "", nil, domain.ErrInvalidArgument},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _, _ := remoteAdapter(t, homeV1, tt.npm, nil)
			orig := readFile(t, v1File(home))
			if _, err := a.Plugins().Update(ctx, tt.id); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if readFile(t, v1File(home)) != orig {
				t.Error("file changed")
			}
		})
	}

	a, home, rem, _ := remoteAdapter(t, homeV1, nil, nil)
	writeFile(t, v1File(home), `{"plugin": [["./plugin/x.ts", {}], ["opencode-t@1.0.0", {}]]}`)
	for _, id := range []string{"./plugin/x.ts", "opencode-t@1.0.0"} {
		if _, err := a.Plugins().Update(ctx, id); !errors.Is(err, domain.ErrReadOnly) {
			t.Errorf("tuple %s: err = %v, want ErrReadOnly", id, err)
		}
	}
	if calls := rem.callLog(); len(calls) != 0 {
		t.Fatalf("remote calls = %q", calls)
	}

	o := testOptions(t, copyHome(t, homeV1), &execxtest.Fake{})
	if _, err := New(o).Plugins().Update(ctx, "@scope/bar@1.2.0"); err == nil || !strings.Contains(err.Error(), "no remote client") {
		t.Fatalf("no remote: err = %v", err)
	}
}

// When npm's latest is not newer than the pin (the same version, an older
// one, or a pre-release over a stable pin), nothing is written: the result
// says the pin is already the latest version, names no file and asks for
// no restart.
func TestOpenCode_PluginUpdate_NotNewerWritesNothing(t *testing.T) {
	for _, latest := range []string{"1.2.0", "1.1.0", "1.3.0-rc.1"} {
		a, home, _, _ := remoteAdapter(t, homeV1, map[string]string{"@scope/bar": latest}, nil)
		orig := readFile(t, v1File(home))
		res, err := a.Plugins().Update(context.Background(), "@scope/bar@1.2.0")
		if err != nil {
			t.Fatalf("%s: %v", latest, err)
		}
		want := domain.OpResult{Output: "@scope/bar@1.2.0 is already at the latest version 1.2.0"}
		if !reflect.DeepEqual(res, want) {
			t.Errorf("%s: res = %+v, want %+v", latest, res, want)
		}
		if readFile(t, v1File(home)) != orig {
			t.Errorf("%s: the file changed", latest)
		}
		assertNoBackup(t, v1File(home))
	}

	// A pre-release pin moves to the final release.
	a, home, _, _ := remoteAdapter(t, homeV1, map[string]string{"opencode-pre": "2.0.0"}, nil)
	writeFile(t, v1File(home), `{"plugin": ["opencode-pre@2.0.0-beta.3"]}`)
	if _, err := a.Plugins().Update(context.Background(), "opencode-pre@2.0.0-beta.3"); err != nil {
		t.Fatal(err)
	}
	if got := rawAt(t, v1File(home), "plugin"); !reflect.DeepEqual(got, []any{"opencode-pre@2.0.0"}) {
		t.Fatalf("plugin = %v", got)
	}
}

func TestOpenCode_PluginSetEnabledUnsupported(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	orig := readFile(t, v1File(home))
	for _, on := range []bool{true, false} {
		if _, err := a.Plugins().SetEnabled(context.Background(), "opencode-foo", on); !errors.Is(err, domain.ErrNotSupported) {
			t.Fatalf("err = %v, want ErrNotSupported", err)
		}
	}
	if readFile(t, v1File(home)) != orig {
		t.Error("file changed")
	}
}

// Filter entries are not plugins, but every plugin edit keeps them, in
// place.
func TestOpenCode_FilterEntriesSurviveEdits(t *testing.T) {
	ctx := context.Background()
	a, home, _, _ := remoteAdapter(t, homeV2, map[string]string{"opencode-wakatime": "2.1.0"}, nil)
	steps := []func() error{
		func() error { _, err := a.Plugins().Install(ctx, "opencode-z"); return err },
		func() error { _, err := a.Plugins().Update(ctx, "opencode-wakatime@2.0.1"); return err },
		func() error { _, err := a.Plugins().Uninstall(ctx, "@acme/opencode-plugin@1.0.0"); return err },
		func() error { _, err := a.Plugins().Uninstall(ctx, "opencode-acme-plugin"); return err },
	}
	for i, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if !strings.Contains(readFile(t, v2File(home)), `"-opencode-unwanted"`) {
			t.Fatalf("step %d dropped the filter entry", i)
		}
	}
	want := []any{"opencode-wakatime@2.1.0", "./plugins/local", "-opencode-unwanted", "opencode-z"}
	if got := rawAt(t, v2File(home), "plugins"); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins = %v, want %v", got, want)
	}

	writeFile(t, v2File(home), `{"plugins": ["*", "-x", "a"]}`)
	if _, err := a.Plugins().Install(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Plugins().Uninstall(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if got := rawAt(t, v2File(home), "plugins"); !reflect.DeepEqual(got, []any{"*", "-x", "b"}) {
		t.Fatalf("plugins = %v", got)
	}
}

// jsonedit cannot address array elements, so a plugin edit rewrites the
// whole array: comments inside it are lost, comments around it are kept.
func TestOpenCode_PluginEdit_CommentsInsideArrayAreLost(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	writeFile(t, v1File(home), "{\n  // kept: outside the array\n  \"plugin\": [\n    // lost: inside the array\n    \"opencode-foo\",\n  ],\n}\n")
	if _, err := a.Plugins().Install(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	want := "{\n  // kept: outside the array\n  \"plugin\": [\n    \"opencode-foo\",\n    \"x\"\n  ],\n}\n"
	if got := readFile(t, v1File(home)); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The plugin array of the wrong type, or a file that does not parse, is
// refused with an error naming the file, and nothing is written.
func TestOpenCode_EditMalformedConfigWritesNothing(t *testing.T) {
	ctx := context.Background()
	ops := map[string]func(a *Adapter) error{
		"plugin install":   func(a *Adapter) error { _, err := a.Plugins().Install(ctx, "x"); return err },
		"plugin uninstall": func(a *Adapter) error { _, err := a.Plugins().Uninstall(ctx, "opencode-foo"); return err },
		"plugin update":    func(a *Adapter) error { _, err := a.Plugins().Update(ctx, "@scope/bar@1.2.0"); return err },
		"mcp add":          func(a *Adapter) error { _, err := a.MCP().Add(ctx, newServer("new")); return err },
		"mcp update":       func(a *Adapter) error { _, err := a.MCP().Update(ctx, newServer("fs")); return err },
		"mcp remove":       func(a *Adapter) error { _, err := a.MCP().Remove(ctx, "fs"); return err },
		"mcp disable":      func(a *Adapter) error { _, err := a.MCP().SetEnabled(ctx, "fs", false); return err },
	}
	for _, content := range []string{`{ "plugin": [ broken`, `{"plugin": "opencode-foo", "mcp": "x"}`} {
		for name, op := range ops {
			t.Run(name, func(t *testing.T) {
				a, home, _, _ := remoteAdapter(t, homeV1, map[string]string{"@scope/bar": "1.3.0"}, nil)
				writeFile(t, v1File(home), content)
				var pe *fsx.ParseError
				if err := op(a); !errors.As(err, &pe) || pe.Path != v1File(home) {
					t.Fatalf("err = %v, want a ParseError naming the file", err)
				}
				if readFile(t, v1File(home)) != content {
					t.Error("file changed")
				}
				assertNoBackup(t, v1File(home))
			})
		}
	}
}

func TestOpenCode_MCPAdd_CreatesConfig(t *testing.T) {
	home := t.TempDir()
	run := &execxtest.Fake{}
	a := New(testOptions(t, home, run))
	res, err := a.MCP().Add(context.Background(), newServer("new"))
	if err != nil {
		t.Fatal(err)
	}
	p := v2File(home)
	got := readFile(t, p)
	if !strings.Contains(got, `"$schema": "https://opencode.ai/config.json"`) || !strings.Contains(got, `"mcp": {`) {
		t.Fatalf("opencode.json = %s", got)
	}
	if res.File != p || !res.RestartHint || len(res.Commands) != 0 {
		t.Fatalf("res = %+v", res)
	}
	assertNoBackup(t, p)
	list := listMCP(t, a)
	if len(list) != 1 || list[0].Name != "new" || list[0].Env["NEW_TOKEN"] != "s3cret-value" {
		t.Fatalf("mcp = %+v", list)
	}
}

// Without a config file, adding a server creates opencode.json in the shape
// of the installed OpenCode.
func TestOpenCode_MCPAdd_NewFileShapeByVersion(t *testing.T) {
	const server = `{
      "type": "local",
      "command": [
        "npx",
        "-y",
        "new-server"
      ],
      "environment": {
        "NEW_TOKEN": "s3cret-value"
      }
    }`
	indent := func(s string) string { return strings.ReplaceAll(s, "\n", "\n  ") }
	v1 := "{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"mcp\": {\n    \"new\": " + server + "\n  }\n}\n"
	v2 := "{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"mcp\": {\n    \"servers\": {\n      \"new\": " +
		indent(server) + "\n    }\n  }\n}\n"
	for _, tt := range []struct {
		name    string
		bin     bool
		version string
		want    string
	}{
		{"no binary", false, "", v2},
		{"v2", true, "2.0.0\n", v2},
		{"v1", true, "opencode 1.19.0\n", v1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			a, _ := versionAdapter(t, home, tt.bin, tt.version)
			if _, err := a.MCP().Add(context.Background(), newServer("new")); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, v2File(home)); got != tt.want {
				t.Fatalf("opencode.json =\n%s\nwant\n%s", got, tt.want)
			}
			if list := listMCP(t, a); len(list) != 1 || list[0].Name != "new" || list[0].Command != "npx" {
				t.Fatalf("mcp = %+v", list)
			}
		})
	}
}

// Adding a server to an existing file with no shape markers writes it in
// the shape of the installed OpenCode: mcp.<name> below 2, else
// mcp.servers.<name>.
func TestOpenCode_MCPAdd_MarkerlessFileShapeByVersion(t *testing.T) {
	for _, tt := range []struct {
		name    string
		bin     bool
		version string
		toks    []string
	}{
		{"v2", true, "2.0.0\n", []string{"mcp", "servers", "new"}},
		{"v1", true, "opencode 1.19.0\n", []string{"mcp", "new"}},
		{"no binary", false, "", []string{"mcp", "servers", "new"}},
	} {
		for i, doc := range []string{
			`{"$schema": "https://opencode.ai/config.json"}`,
			`{"$schema": "https://opencode.ai/config.json", "mcp": {}}`,
		} {
			t.Run(fmt.Sprintf("%s/%d", tt.name, i), func(t *testing.T) {
				home := t.TempDir()
				a, _ := versionAdapter(t, home, tt.bin, tt.version)
				p := v2File(home)
				writeFile(t, p, doc)
				if _, err := a.MCP().Add(context.Background(), newServer("new")); err != nil {
					t.Fatal(err)
				}
				got, ok := rawAt(t, p, tt.toks...).(map[string]any)
				if !ok || got["type"] != "local" {
					t.Fatalf("%v = %v in\n%s", tt.toks, got, readFile(t, p))
				}
				if list := listMCP(t, a); len(list) != 1 || list[0].Name != "new" || list[0].Enabled == nil || !*list[0].Enabled {
					t.Fatalf("mcp = %+v", list)
				}
			})
		}
	}
}

// A server is written in the file's shape: V1 at mcp.<name> with
// "enabled", V2 at mcp.servers.<name> with "disabled". An enabled server
// gets no flag (OpenCode's default).
func TestOpenCode_MCPAdd_KeepsShape(t *testing.T) {
	for _, tt := range []struct {
		fixture string
		file    func(string) string
		toks    func(name string) []string
		flag    string
		off     bool
	}{
		{homeV1, v1File, func(n string) []string { return []string{"mcp", n} }, "enabled", false},
		{homeV2, v2File, func(n string) []string { return []string{"mcp", "servers", n} }, "disabled", true},
	} {
		t.Run(tt.fixture, func(t *testing.T) {
			a, home, run := newTestAdapter(t, tt.fixture)
			ctx := context.Background()
			res, err := a.MCP().Add(ctx, newServer("new"))
			if err != nil {
				t.Fatal(err)
			}
			assertFileEdit(t, res, tt.file(home), run)
			if _, err := a.MCP().Add(ctx, remoteServer("remote")); err != nil {
				t.Fatal(err)
			}
			wantLocal := map[string]any{
				"type": "local", "command": []any{"npx", "-y", "new-server"},
				"environment": map[string]any{"NEW_TOKEN": "s3cret-value"},
			}
			if got := rawAt(t, tt.file(home), tt.toks("new")...); !reflect.DeepEqual(got, wantLocal) {
				t.Fatalf("new = %v, want %v", got, wantLocal)
			}
			wantRemote := map[string]any{
				"type": "remote", "url": "https://new.example.com/mcp",
				"headers": map[string]any{"Authorization": "Bearer s3cret-header"},
				tt.flag:   tt.off,
			}
			if got := rawAt(t, tt.file(home), tt.toks("remote")...); !reflect.DeepEqual(got, wantRemote) {
				t.Fatalf("remote = %v, want %v", got, wantRemote)
			}
			got, err := a.MCP().Get(ctx, "remote")
			if err != nil || got.Enabled == nil || *got.Enabled || got.Headers["Authorization"] != "Bearer s3cret-header" {
				t.Fatalf("Get = %+v, %v", got, err)
			}
		})
	}
}

func TestOpenCode_MCPAdd_NameWithSlash(t *testing.T) {
	for _, fixture := range []string{homeV1, homeV2} {
		a, home, _ := newTestAdapter(t, fixture)
		ctx := context.Background()
		if _, err := a.MCP().Add(ctx, newServer("a/b~c")); err != nil {
			t.Fatal(err)
		}
		p := v1File(home)
		if fixture == homeV2 {
			p = v2File(home)
		}
		if !strings.Contains(readFile(t, p), `"a/b~c": {`) {
			t.Fatalf("file = %s", readFile(t, p))
		}
		if got, err := a.MCP().Get(ctx, "a/b~c"); err != nil || got.Command != "npx" {
			t.Fatalf("Get = %+v, %v", got, err)
		}
		if _, err := a.MCP().SetEnabled(ctx, "a/b~c", false); err != nil {
			t.Fatal(err)
		}
		if _, err := a.MCP().Remove(ctx, "a/b~c"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.MCP().Get(ctx, "a/b~c"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	}
}

func TestOpenCode_MCPAdd_Rejections(t *testing.T) {
	masked := newServer("new")
	masked.Env = map[string]string{"NEW_TOKEN": domain.SecretMask}
	sse := remoteServer("new")
	sse.Transport = domain.TransportSSE
	ws := remoteServer("new")
	ws.Transport = domain.TransportWS
	badUTF8 := newServer("new")
	badUTF8.Env = map[string]string{"NEW_TOKEN": "s3cret\xff"}
	for _, tt := range []struct {
		name string
		s    domain.MCPServer
		want error
	}{
		{"masked secret", masked, domain.ErrInvalidArgument},
		{"empty name", newServer(""), domain.ErrInvalidArgument},
		{"no command", domain.MCPServer{Name: "x", Transport: domain.TransportStdio}, domain.ErrInvalidArgument},
		{"sse", sse, domain.ErrNotSupported},
		{"ws", ws, domain.ErrNotSupported},
		{"invalid utf-8", badUTF8, domain.ErrInvalidArgument},
		{"exists", newServer("fs"), domain.ErrConflict},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t, homeV1)
			orig := readFile(t, v1File(home))
			_, err := a.MCP().Add(context.Background(), tt.s)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "fixture-") {
				t.Errorf("error leaks a secret: %v", err)
			}
			if readFile(t, v1File(home)) != orig {
				t.Error("file changed")
			}
			assertNoBackup(t, v1File(home))
		})
	}
}

// An edit replaces the server: Extra is exactly the incoming server's, so a
// key it leaves out (cwd) is removed and a new one is added.
func TestOpenCode_MCPEdit_ReplacesExtra(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV1)
	ctx := context.Background()
	cur, err := a.MCP().Get(ctx, "fs")
	if err != nil {
		t.Fatal(err)
	}
	cur.Args = []string{"-y", "@modelcontextprotocol/server-filesystem", "/srv"}
	cur.Env = map[string]string{"API_KEY": "rotated-key"}
	cur.Extra = map[string]any{"timeout": float64(5000)}
	res, err := a.MCP().Update(ctx, cur)
	if err != nil {
		t.Fatal(err)
	}
	assertFileEdit(t, res, v1File(home), run)
	got, err := a.MCP().Get(ctx, "fs")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, cur) {
		t.Fatalf("got %+v, want %+v", got, cur)
	}
	text := readFile(t, v1File(home))
	if strings.Contains(text, `"cwd"`) || strings.Contains(text, "fixture-key") || !strings.Contains(text, "fixture-token") {
		t.Fatalf("file = %s", text)
	}
}

// Members whose value does not change keep their bytes (layout, comments,
// number spelling), and the members keep their order.
func TestOpenCode_MCPEdit_KeepsUnchangedMembers(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV2)
	ctx := context.Background()
	cur, err := a.MCP().Get(ctx, "playwright")
	if err != nil {
		t.Fatal(err)
	}
	cur.Env = map[string]string{"PW_TOKEN": "rotated"}
	if _, err := a.MCP().Update(ctx, cur); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(readFile(t, filepath.Join("testdata", homeV2, ".config", "opencode", "opencode.json")),
		`"PW_TOKEN": "fixture-pw"`, `"PW_TOKEN": "rotated"`, 1)
	if got := readFile(t, v2File(home)); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	writeFile(t, v2File(home), `{
  "plugins": [],
  "mcp": {
    "servers": {
      "x": {
        // started on demand
        "type": "local",
        "command": ["x"], // the binary
        "timeout": {"catalog": 30000.0, "execution": 1e3}
      }
    }
  }
}`)
	cur, err = a.MCP().Get(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	cur.Enabled = ptr(false)
	if _, err := a.MCP().Update(ctx, cur); err != nil {
		t.Fatal(err)
	}
	want = `{
  "plugins": [],
  "mcp": {
    "servers": {
      "x": {
        // started on demand
        "type": "local",
        "command": ["x"], // the binary
        "timeout": {"catalog": 30000.0, "execution": 1e3},
        "disabled": true
      }
    }
  }
}`
	if got := readFile(t, v2File(home)); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A server whose value is null is written whole.
func TestOpenCode_MCPEdit_NullServer(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	writeFile(t, v1File(home), `{"mcp": {"fs": null}}`)
	if _, err := a.MCP().Update(context.Background(), newServer("fs")); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"type": "local", "command": []any{"npx", "-y", "new-server"},
		"environment": map[string]any{"NEW_TOKEN": "s3cret-value"},
	}
	if got := rawAt(t, v1File(home), "mcp", "fs"); !reflect.DeepEqual(got, want) {
		t.Fatalf("fs = %v, want %v", got, want)
	}
}

// Switching a server's transport drops the old transport's keys.
func TestOpenCode_MCPEdit_TransportSwitch(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	ctx := context.Background()
	cur, err := a.MCP().Get(ctx, "fs")
	if err != nil {
		t.Fatal(err)
	}
	next := domain.MCPServer{
		Name: "fs", Transport: domain.TransportHTTP, URL: "https://fs.example.com/mcp",
		Headers: map[string]string{"X-Key": "new-secret"}, Enabled: cur.Enabled,
	}
	if _, err := a.MCP().Update(ctx, next); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"type": "remote", "url": "https://fs.example.com/mcp",
		"headers": map[string]any{"X-Key": "new-secret"}, "enabled": true,
	}
	if got := rawAt(t, v1File(home), "mcp", "fs"); !reflect.DeepEqual(got, want) {
		t.Fatalf("fs = %v, want %v", got, want)
	}
}

// Enabled nil keeps the stored flag; a value writes the shape's flag.
func TestOpenCode_MCPEdit_EnabledFlag(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	ctx := context.Background()
	cur, err := a.MCP().Get(ctx, "docs")
	if err != nil {
		t.Fatal(err)
	}
	cur.Enabled = nil
	if _, err := a.MCP().Update(ctx, cur); err != nil {
		t.Fatal(err)
	}
	if got := rawAt(t, v1File(home), "mcp", "docs", "enabled"); got != false {
		t.Fatalf("enabled = %v, want the stored false", got)
	}
	cur.Enabled = ptr(true)
	if _, err := a.MCP().Update(ctx, cur); err != nil {
		t.Fatal(err)
	}
	if got := rawAt(t, v1File(home), "mcp", "docs", "enabled"); got != true {
		t.Fatalf("enabled = %v, want true", got)
	}
}

func TestOpenCode_MCPEdit_Rejections(t *testing.T) {
	masked := newServer("fs")
	masked.Env = map[string]string{"API_KEY": domain.SecretMask}
	sse := remoteServer("fs")
	sse.Transport = domain.TransportSSE
	for _, tt := range []struct {
		name string
		s    domain.MCPServer
		want error
	}{
		{"missing", newServer("nope"), domain.ErrNotFound},
		{"masked secret", masked, domain.ErrInvalidArgument},
		{"sse", sse, domain.ErrNotSupported},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, home, _ := newTestAdapter(t, homeV1)
			orig := readFile(t, v1File(home))
			_, err := a.MCP().Update(context.Background(), tt.s)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "fixture-") {
				t.Errorf("error leaks a secret: %v", err)
			}
			if readFile(t, v1File(home)) != orig {
				t.Error("file changed")
			}
		})
	}
	a := New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := a.MCP().Update(context.Background(), newServer("fs")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no config file: err = %v, want ErrNotFound", err)
	}
}

func TestOpenCode_MCPRemove(t *testing.T) {
	ctx := context.Background()
	a, home, run := newTestAdapter(t, homeV1)
	res, err := a.MCP().Remove(ctx, "fs")
	if err != nil {
		t.Fatal(err)
	}
	assertFileEdit(t, res, v1File(home), run)
	text := readFile(t, v1File(home))
	if strings.Contains(text, `"fs"`) || strings.Contains(text, "fixture-key") || !strings.Contains(text, `"docs"`) ||
		!strings.Contains(text, "// npm plugins OpenCode installs at startup") {
		t.Fatalf("file = %s", text)
	}
	if _, err := a.MCP().Remove(ctx, "fs"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if _, err := a.MCP().Remove(ctx, ""); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v, want ErrInvalidArgument", err)
	}

	a, home, _ = newTestAdapter(t, homeV2)
	if _, err := a.MCP().Remove(ctx, "search"); err != nil {
		t.Fatal(err)
	}
	if got := rawAt(t, v2File(home), "mcp", "servers", "search"); got != nil {
		t.Fatalf("search = %v", got)
	}
	if list := listMCP(t, a); len(list) != 1 || list[0].Name != "playwright" {
		t.Fatalf("mcp = %+v", list)
	}

	a = New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := a.MCP().Remove(ctx, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no config file: err = %v, want ErrNotFound", err)
	}
}

// Disabling sets the V1 enabled flag to false; the entry stays.
func TestOpenCode_MCPDisable_SetsEnabledFalse(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV1)
	ctx := context.Background()
	res, err := a.MCP().SetEnabled(ctx, "fs", false)
	if err != nil {
		t.Fatal(err)
	}
	assertFileEdit(t, res, v1File(home), run)
	got, err := a.MCP().Get(ctx, "fs")
	if err != nil || got.Enabled == nil || *got.Enabled || got.Command != "npx" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if v := rawAt(t, v1File(home), "mcp", "fs", "enabled"); v != false {
		t.Fatalf("enabled = %v", v)
	}
	if strings.Count(readFile(t, v1File(home)), `"enabled": false`) != 2 {
		t.Fatalf("file = %s", readFile(t, v1File(home)))
	}
	if _, err := a.MCP().SetEnabled(ctx, "fs", true); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, v1File(home), "mcp", "fs", "enabled"); v != true {
		t.Fatalf("enabled = %v", v)
	}
}

// Disabling a V2 server sets "disabled": true; only that value changes.
func TestOpenCode_MCPDisable_V2Golden(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV2)
	res, err := a.MCP().SetEnabled(context.Background(), "playwright", false)
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, readFile(t, v2File(home)), "mcp_disable_v2.golden")
	assertFileEdit(t, res, v2File(home), run)
}

// Enabling a V2 server writes "disabled": false, and a server without the
// flag gets it.
func TestOpenCode_MCPSetEnabled_V2(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV2)
	ctx := context.Background()
	if _, err := a.MCP().SetEnabled(ctx, "search", true); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, v2File(home), "mcp", "servers", "search", "disabled"); v != false {
		t.Fatalf("disabled = %v", v)
	}
	writeFile(t, v2File(home), `{"mcp": {"servers": {"x": {"type": "remote", "url": "https://x"}}}}`)
	if _, err := a.MCP().SetEnabled(ctx, "x", false); err != nil {
		t.Fatal(err)
	}
	if v := rawAt(t, v2File(home), "mcp", "servers", "x"); !reflect.DeepEqual(v, map[string]any{"type": "remote", "url": "https://x", "disabled": true}) {
		t.Fatalf("x = %v", v)
	}
}

// Comments in a V2 opencode.jsonc survive an MCP edit.
func TestOpenCode_MCPEdit_V2JSONCComments(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV2)
	if err := os.Remove(v2File(home)); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(configDir(home), "opencode.jsonc")
	writeFile(t, p, "{\n  // servers\n  \"mcp\": {\n    \"servers\": {\n      // the browser\n      \"pw\": {\n        \"type\": \"local\",\n        \"command\": [\"npx\", \"@playwright/mcp\"] // pinned\n      }\n    }\n  }\n}\n")
	if _, err := a.MCP().SetEnabled(context.Background(), "pw", false); err != nil {
		t.Fatal(err)
	}
	want := "{\n  // servers\n  \"mcp\": {\n    \"servers\": {\n      // the browser\n      \"pw\": {\n        \"type\": \"local\",\n        \"command\": [\"npx\", \"@playwright/mcp\"], // pinned\n        \"disabled\": true\n      }\n    }\n  }\n}\n"
	if got := readFile(t, p); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestOpenCode_MCPSetEnabled_NotFound(t *testing.T) {
	a, home, _ := newTestAdapter(t, homeV1)
	orig := readFile(t, v1File(home))
	if _, err := a.MCP().SetEnabled(context.Background(), "nope", false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if _, err := a.MCP().SetEnabled(context.Background(), "", false); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v, want ErrInvalidArgument", err)
	}
	if readFile(t, v1File(home)) != orig {
		t.Error("file changed")
	}
	a = New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if _, err := a.MCP().SetEnabled(context.Background(), "x", true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no config file: err = %v, want ErrNotFound", err)
	}
}

func TestOpenCode_SkillDelete(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV1)
	ctx := context.Background()
	cfg := configDir(home)
	if _, err := a.Skills().Delete(ctx, "../etc"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("traversal err = %v", err)
	}
	if _, err := a.Skills().Delete(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	for _, rel := range []string{filepath.Join("skills", "k1"), filepath.Join("skill", "k2"), filepath.Join("skills", "shared1")} {
		name := filepath.Base(rel)
		res, err := a.Skills().Delete(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if res.File != filepath.Join(cfg, rel) {
			t.Errorf("File = %q", res.File)
		}
		if _, err := os.Lstat(filepath.Join(cfg, rel)); !os.IsNotExist(err) {
			t.Fatalf("%s still there: %v", rel, err)
		}
	}
	// A shared skill loses only its link.
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "shared1", "SKILL.md")); err != nil {
		t.Fatalf("shared skill target removed: %v", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v", calls)
	}
}

func TestOpenCode_SkillUpdate(t *testing.T) {
	a, home, run := newTestAdapter(t, homeV1)
	ctx := context.Background()
	if _, err := a.Skills().Update(ctx, "k1"); !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("user skill err = %v, want ErrNotSupported", err)
	}
	if _, err := a.Skills().Update(ctx, "../x"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("traversal err = %v", err)
	}
	if _, err := a.Skills().Update(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v", calls)
	}
	if _, err := a.Skills().Update(ctx, "shared1"); err != nil {
		t.Fatal(err)
	}
	calls := run.CallLog()
	if len(calls) != 1 || calls[0].Path != "/fake/bin/npx" || calls[0].Dir != home ||
		!slices.Equal(calls[0].Args, []string{"--yes", "skills@1", "update", "-g", "shared1"}) {
		t.Fatalf("calls = %+v", calls)
	}
}
