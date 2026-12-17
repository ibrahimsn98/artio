package tomledit

import (
	"bytes"
	"errors"
	"flag"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden from the current output")

func readInput(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".input.toml")) //nolint:gosec // G304: fixed test fixtures
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lineDiff drops the lines a and b share at the start and at the end and
// returns what is left of each: the lines an edit removed and added.
func lineDiff(a, b []byte) (removed, added []string) {
	al, bl := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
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

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil { //nolint:gosec // G306: test fixture
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // G304: fixed test fixtures
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		rm, add := lineDiff(want, got)
		t.Errorf("%s mismatch\n--- golden\n%s\n+++ got\n%s\n(full output)\n%s", path,
			strings.Join(rm, "\n"), strings.Join(add, "\n"), got)
	}
}

// runGolden parses the named fixture, applies edit, compares the result to
// the golden file and checks the result still parses.
func runGolden(t *testing.T, name string, edit func(d *Doc) error) (in, out []byte) {
	t.Helper()
	in = readInput(t, name)
	d, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := edit(d); err != nil {
		t.Fatal(err)
	}
	out = mustBytes(t, d)
	checkGolden(t, name, out)
	if _, err := Parse(out); err != nil {
		t.Fatalf("output does not parse: %v\n%s", err, out)
	}
	return in, out
}

func mustParse(t *testing.T, s string) *Doc {
	t.Helper()
	d, err := Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func mustBytes(t *testing.T, d *Doc) []byte {
	t.Helper()
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func wantLines(t *testing.T, before, after []byte, wantRemoved, wantAdded []string) {
	t.Helper()
	rm, add := lineDiff(before, after)
	if len(rm) == 0 {
		rm = nil
	}
	if len(add) == 0 {
		add = nil
	}
	if !reflect.DeepEqual(rm, wantRemoved) || !reflect.DeepEqual(add, wantAdded) {
		t.Fatalf("changed lines\n removed: %q\n added:   %q\nwant\n removed: %q\n added:   %q",
			rm, add, wantRemoved, wantAdded)
	}
}

// decode decodes a TOML document with go-toml, independently of this package.
func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := toml.Unmarshal(b, &m); err != nil {
		t.Fatalf("decode: %v\n%s", err, b)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m
}

// normalize returns v as go-toml decodes it after encoding it, e.g. []string
// becomes []any and int becomes int64.
func normalize(t *testing.T, v any) any {
	t.Helper()
	b, err := toml.Marshal(map[string]any{"v": v})
	if err != nil {
		t.Fatal(err)
	}
	return decode(t, b)["v"]
}

// at walks a decoded document along path.
func at(m map[string]any, path ...string) (any, bool) {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func wantValue(t *testing.T, out []byte, want any, path ...string) {
	t.Helper()
	got, ok := at(decode(t, out), path...)
	if !ok {
		t.Fatalf("%q missing from output\n%s", path, out)
	}
	if w := normalize(t, want); !reflect.DeepEqual(got, w) {
		t.Fatalf("%q = %#v, want %#v", path, got, w)
	}
}

func wantUnchanged(t *testing.T, d *Doc, in string) {
	t.Helper()
	if got := string(mustBytes(t, d)); got != in {
		t.Fatalf("document changed on error:\n%s", got)
	}
}

const (
	browser = "browser@openai-bundled"
	project = "/Users/x/code/app"
)

// --- Golden tests -----------------------------------------------------------

func TestSetKey_TogglePluginEnabled(t *testing.T) {
	in, out := runGolden(t, "toggle_plugin", func(d *Doc) error {
		return d.SetKey([]string{"plugins", browser}, "enabled", false)
	})
	wantLines(t, in, out, []string{"enabled = true"}, []string{"enabled = false"})
	wantValue(t, out, false, "plugins", browser, "enabled")
}

func TestReplaceTable_MCPWithEnvSubtable(t *testing.T) {
	v := map[string]any{
		"command":             "npx",
		"args":                []string{"-y", "@example/repl-mcp"},
		"startup_timeout_sec": 30,
		"env": map[string]any{
			"NODE_ENV": "production",
			"API_KEY":  "example-key",
		},
	}
	in, out := runGolden(t, "replace_mcp", func(d *Doc) error {
		return d.ReplaceTable([]string{"mcp_servers", "node_repl"}, v)
	})
	if !bytes.Contains(out, []byte("\n\n# Trusted project directories.\n[projects.\"/Users/x/code/app\"]\n")) {
		t.Fatalf("comment above the next table lost:\n%s", out)
	}
	wantValue(t, out, v, "mcp_servers", "node_repl")
	inDoc, outDoc := decode(t, in), decode(t, out)
	delete(inDoc, "mcp_servers")
	delete(outDoc, "mcp_servers")
	if !reflect.DeepEqual(inDoc, outDoc) {
		t.Fatal("ReplaceTable changed other tables")
	}
}

func TestRemoveTable_RemovesSubtables(t *testing.T) {
	in, out := runGolden(t, "remove_mcp", func(d *Doc) error {
		return d.RemoveTable([]string{"mcp_servers", "node_repl"})
	})
	wantLines(t, in, out, []string{
		`[mcp_servers.node_repl]`,
		`command = "node"`,
		`args = ["--experimental-repl-await", "/opt/mcp/repl.js"]`,
		`startup_timeout_sec = 30`,
		``,
		`[mcp_servers.node_repl.env]`,
		`NODE_ENV = "development"`,
		`REPL_TOKEN = "example-token"`,
		``,
	}, nil)
	if _, ok := decode(t, out)["mcp_servers"]; ok {
		t.Fatalf("mcp_servers still present:\n%s", out)
	}
}

func TestTOML_DottedNameQuoted(t *testing.T) {
	table := []string{"mcp_servers", "a.b"}
	_, out := runGolden(t, "dotted_name", func(d *Doc) error {
		if err := d.ReplaceTable(table, map[string]any{"command": "uvx", "args": []string{"a.b-mcp"}}); err != nil {
			return err
		}
		// The quoted header is found again by the next edit.
		return d.SetKey(table, "enabled", true)
	})
	if !bytes.Contains(out, []byte("\n[mcp_servers.\"a.b\"]\n")) {
		t.Fatalf("header not quoted:\n%s", out)
	}
	if n := bytes.Count(out, []byte(`"a.b"]`)); n != 1 {
		t.Fatalf("header written %d times:\n%s", n, out)
	}
	d, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	wantValue(t, mustBytes(t, d), "uvx", "mcp_servers", "a.b", "command")
	wantValue(t, out, true, "mcp_servers", "a.b", "enabled")
}

func TestSetKey_NewKeyLandsBeforeSubtable(t *testing.T) {
	in, out := runGolden(t, "setkey_before_subtable", func(d *Doc) error {
		return d.SetKey([]string{"mcp_servers", "node_repl"}, "startup_timeout_sec", 60)
	})
	wantLines(t, in, out, nil, []string{"startup_timeout_sec = 60"})
	wantValue(t, out, 60, "mcp_servers", "node_repl", "startup_timeout_sec")
}

func TestSetKey_RootKeys(t *testing.T) {
	_, out := runGolden(t, "setkey_root", func(d *Doc) error {
		if err := d.SetKey(nil, "model", "gpt-5-codex"); err != nil {
			return err
		}
		return d.SetKey([]string{}, "approval_policy", "on-request")
	})
	wantValue(t, out, "on-request", "approval_policy")
	if _, ok := at(decode(t, out), "plugins", browser, "approval_policy"); ok {
		t.Fatal("root key landed in a table")
	}
}

func TestSetKey_MultilineArrayReplaced(t *testing.T) {
	in, out := runGolden(t, "setkey_multiline_array", func(d *Doc) error {
		return d.SetKey([]string{"mcp_servers", "node_repl"}, "args", []string{"/opt/mcp/repl.js"})
	})
	wantLines(t, in, out, []string{
		`args = [`,
		`  "--experimental-repl-await", # await support`,
		`  "/opt/mcp/repl.js",`,
		`] # launcher args`,
	}, []string{`args = ["/opt/mcp/repl.js"] # launcher args`})
}

func TestReplaceTable_MinimalDiff(t *testing.T) {
	in, out := runGolden(t, "replace_minimal", func(d *Doc) error {
		return d.ReplaceTable([]string{"mcp_servers", "docs"}, map[string]any{
			"command":             "npx",
			"args":                []any{"-y", "@example/docs-mcp"},
			"startup_timeout_sec": 45,
			"enabled":             true,
			"env":                 map[string]string{"DOCS_TOKEN": "example"},
		})
	})
	// Unchanged keys keep their exact spelling (spacing, literal quotes and
	// comments); the changed value, the removed key and the new key are the
	// only lines that differ.
	wantLines(t, in, out,
		[]string{`startup_timeout_sec = 30`, `tool_timeout_sec = 60.0`},
		[]string{`startup_timeout_sec = 45`, `enabled = true`})
}

func TestReplaceTable_RemovesStaleSubtable(t *testing.T) {
	_, out := runGolden(t, "replace_stale_subtable", func(d *Doc) error {
		return d.ReplaceTable([]string{"mcp_servers", "api"}, map[string]any{
			"url":          "https://api.example.com/mcp",
			"http_headers": map[string]any{"X-Team": "core"},
		})
	})
	if _, ok := at(decode(t, out), "mcp_servers", "api", "env"); ok {
		t.Fatalf("stale env subtable kept:\n%s", out)
	}
	wantValue(t, out, "core", "mcp_servers", "api", "http_headers", "X-Team")
}

func TestRemoveTable_AttachedComments(t *testing.T) {
	_, out := runGolden(t, "remove_comments", func(d *Doc) error {
		return d.RemoveTable([]string{"mcp_servers", "node_repl"})
	})
	for _, gone := range []string{"REPL server", "Remove this block", "Arguments follow"} {
		if bytes.Contains(out, []byte(gone)) {
			t.Errorf("comment %q of the removed table kept:\n%s", gone, out)
		}
	}
	if !bytes.Contains(out, []byte("model = \"gpt-5-codex\"\n\n# Trusted project directories.\n[projects.")) {
		t.Errorf("comment of the next table lost or blank lines doubled:\n%s", out)
	}
}

func TestRemoveTable_KeepsFreeStandingComments(t *testing.T) {
	_, out := runGolden(t, "remove_freestanding", func(d *Doc) error {
		if err := d.RemoveTable([]string{"mcp_servers", "node_repl"}); err != nil {
			return err
		}
		return d.RemoveTable([]string{"projects", project})
	})
	if bytes.Contains(out, []byte("Arguments follow")) {
		t.Errorf("comment between the removed keys kept:\n%s", out)
	}
	for _, kept := range []string{"# args = [", "# Env for the REPL", "# ===== Projects =====", "# vim: ft=toml"} {
		if !bytes.Contains(out, []byte(kept)) {
			t.Errorf("free-standing comment %q removed:\n%s", kept, out)
		}
	}
}

func TestHeader_Normalization(t *testing.T) {
	in, out := runGolden(t, "header_normalization", func(d *Doc) error {
		if err := d.SetKey([]string{"plugins", browser}, "enabled", false); err != nil {
			return err
		}
		if err := d.SetKey([]string{"plugins", "github@openai-bundled"}, "enabled", false); err != nil {
			return err
		}
		return d.SetKey([]string{"mcp_servers", "node_repl"}, "command", "npx")
	})
	if n := bytes.Count(out, []byte("[")); n != bytes.Count(in, []byte("[")) {
		t.Fatalf("a header was appended instead of matched:\n%s", out)
	}
}

func TestMultilineString_NotAHeader(t *testing.T) {
	_, out := runGolden(t, "multiline_string", func(d *Doc) error {
		if err := d.SetKey([]string{"mcp_servers", "script"}, "enabled", false); err != nil {
			return err
		}
		if err := d.SetKey([]string{"mcp_servers", "fake"}, "command", "y"); err != nil {
			return err
		}
		return d.RemoveTable([]string{"mcp_servers", "fake2"})
	})
	m := decode(t, out)
	if v, _ := at(m, "mcp_servers", "script", "description"); v != "This is not a header:\n[mcp_servers.fake]\nenabled = true\n" {
		t.Fatalf("multi-line string changed: %q", v)
	}
	wantValue(t, out, false, "mcp_servers", "script", "enabled")
	wantValue(t, out, "y", "mcp_servers", "fake", "command")
}

func TestArrayOfTables_Boundary(t *testing.T) {
	_, out := runGolden(t, "array_tables", func(d *Doc) error {
		// [[profiles]] ends [mcp_servers.a]: the key lands above it.
		if err := d.SetKey([]string{"mcp_servers", "a"}, "enabled", true); err != nil {
			return err
		}
		return d.RemoveTable([]string{"mcp_servers", "b"})
	})
	profiles, _ := at(decode(t, out), "profiles")
	if arr, ok := profiles.([]any); !ok || len(arr) != 2 {
		t.Fatalf("profiles changed: %#v", profiles)
	}
	if _, ok := at(decode(t, out), "profiles", "enabled"); ok {
		t.Fatal("key landed in the array of tables")
	}
	// Array-of-tables are never edited.
	d := mustParse(t, string(out))
	for _, err := range []error{
		d.SetKey([]string{"profiles"}, "x", 1),
		d.ReplaceTable([]string{"profiles"}, map[string]any{"x": 1}),
		d.RemoveTable([]string{"profiles"}),
		d.SetKey([]string{"profiles", "sub"}, "x", 1),
	} {
		if !errors.Is(err, ErrUnsupportedLayout) {
			t.Errorf("edit of an array of tables: err = %v, want ErrUnsupportedLayout", err)
		}
	}
	wantUnchanged(t, d, string(out))
}

func TestCRLF(t *testing.T) {
	_, out := runGolden(t, "crlf", func(d *Doc) error {
		if err := d.SetKey([]string{"plugins", browser}, "enabled", false); err != nil {
			return err
		}
		if err := d.SetKey(nil, "model_reasoning_effort", "high"); err != nil {
			return err
		}
		if err := d.ReplaceTable([]string{"mcp_servers", "node_repl"}, map[string]any{
			"command": "node",
			"args":    []string{"repl.js"},
			"env":     map[string]any{"A": "1", "B": "2"},
		}); err != nil {
			return err
		}
		return d.SetKey([]string{"projects", project}, "trust_level", "trusted")
	})
	if n := bytes.Count(out, []byte("\n")); n != bytes.Count(out, []byte("\r\n")) {
		t.Fatalf("mixed line endings:\n%q", out)
	}
}

func TestNoFinalNewline(t *testing.T) {
	_, out := runGolden(t, "no_final_newline", func(d *Doc) error {
		if err := d.SetKey([]string{"mcp_servers", "old"}, "args", []string{"a"}); err != nil {
			return err
		}
		return d.SetKey([]string{"projects", project}, "trust_level", "trusted")
	})
	if bytes.HasSuffix(out, []byte("\n")) {
		t.Fatalf("final newline added:\n%q", out)
	}
	d := mustParse(t, string(out))
	if err := d.RemoveTable([]string{"projects", project}); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveTable([]string{"mcp_servers", "old"}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "model = \"o3\"\n\n[plugins.\"browser@openai-bundled\"]\nenabled = true"; got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// --- Unsupported layouts ----------------------------------------------------

func TestUnsupportedLayout(t *testing.T) {
	for name, in := range map[string]string{
		"dotted keys":   "[mcp_servers]\nfoo.command = \"x\"\nfoo.args = [\"a\"]\n",
		"inline table":  "[mcp_servers]\nfoo = { command = \"x\" }\n",
		"root dotted":   "mcp_servers.foo.command = \"x\"\n",
		"root inline":   "mcp_servers = { foo = { command = \"x\" } }\n",
		"inline parent": "mcp_servers = {}\n",
	} {
		t.Run(name, func(t *testing.T) {
			for op, edit := range map[string]func(d *Doc) error{
				"SetKey": func(d *Doc) error { return d.SetKey([]string{"mcp_servers", "foo"}, "enabled", false) },
				"ReplaceTable": func(d *Doc) error {
					return d.ReplaceTable([]string{"mcp_servers", "foo"}, map[string]any{"command": "y"})
				},
				"RemoveTable":  func(d *Doc) error { return d.RemoveTable([]string{"mcp_servers", "foo"}) },
				"SetKey child": func(d *Doc) error { return d.SetKey([]string{"mcp_servers", "foo", "env"}, "A", "1") },
			} {
				if name == "inline parent" && op == "RemoveTable" {
					continue // nothing to remove
				}
				d := mustParse(t, in)
				if err := edit(d); !errors.Is(err, ErrUnsupportedLayout) {
					t.Errorf("%s: err = %v, want ErrUnsupportedLayout", op, err)
				}
				wantUnchanged(t, d, in)
			}
		})
	}
}

func TestReplaceTable_DottedKeysInsideTableUnsupported(t *testing.T) {
	const in = "[mcp_servers.foo]\ncommand = \"x\"\nenv.A = \"1\"\n"
	d := mustParse(t, in)
	err := d.ReplaceTable([]string{"mcp_servers", "foo"}, map[string]any{"command": "y"})
	if !errors.Is(err, ErrUnsupportedLayout) {
		t.Fatalf("err = %v, want ErrUnsupportedLayout", err)
	}
	wantUnchanged(t, d, in)
	// SetKey of a plain key next to dotted keys is fine.
	if err := d.SetKey([]string{"mcp_servers", "foo"}, "command", "y"); err != nil {
		t.Fatal(err)
	}
}

// A target that does not exist is absent, even under a parent defined
// inline; one that exists without a header of its own cannot be removed.
func TestRemoveTable_InlineParentAbsentIsNoop(t *testing.T) {
	for _, in := range []string{
		"mcp_servers = {}\n",
		"mcp_servers = { bar = { command = \"x\" } }\n",
		"[mcp_servers]\nbar.command = \"x\"\n",
		"[mcp_servers]\nfoo = \"x\"\n[a]\n",
	} {
		d := mustParse(t, in)
		target := []string{"mcp_servers", "foo"}
		if strings.Contains(in, "foo") {
			target = []string{"mcp_servers", "foo", "env"} // below a string value
		}
		if err := d.RemoveTable(target); err != nil {
			t.Errorf("RemoveTable %q from %q: %v, want nil", target, in, err)
		}
		wantUnchanged(t, d, in)
	}
}

func TestRemoveTable_InlineDefinedUnsupported(t *testing.T) {
	for _, in := range []string{
		"mcp_servers = { foo = { command = \"x\" } }\n",
		"[mcp_servers]\nfoo = { command = \"x\" }\n",
		"[mcp_servers]\nfoo.command = \"x\"\n",
		"mcp_servers.foo = {}\n",
		"[mcp_servers]\nfoo = \"a key, not a table\"\n",
	} {
		d := mustParse(t, in)
		if err := d.RemoveTable([]string{"mcp_servers", "foo"}); !errors.Is(err, ErrUnsupportedLayout) {
			t.Errorf("RemoveTable from %q: err = %v, want ErrUnsupportedLayout", in, err)
		}
		wantUnchanged(t, d, in)
	}
}

// --- Behaviour tests --------------------------------------------------------

func TestParse_Invalid(t *testing.T) {
	for _, in := range []string{
		`a = `,
		`[a`,
		"a = 1\na = 2\n",
		"[a]\nx = 1\n[a]\ny = 2\n",
		`a = "unterminated`,
		`= 1`,
		`a = 1 b = 2`,
		"[a] x = 1\n",
		"a = 1\rb = 2\n",
		"\ufeffa = 1\n",
		"a = \"\xff\"\n",
	} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("Parse(%q): want error", in)
		}
	}
}

func TestParse_RoundTripsFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.input.toml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	extra := []string{"", "\n", "a = 1", "a = 1\n\n\n", "# only a comment", "  \t\n"}
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // G304: fixed test fixtures
		if err != nil {
			t.Fatal(err)
		}
		extra = append(extra, string(b))
	}
	for _, in := range extra {
		d, err := Parse([]byte(in))
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got := string(mustBytes(t, d)); got != in {
			t.Errorf("Bytes() after Parse differs from input %q: %q", in, got)
		}
	}
}

func TestParse_DoesNotAliasInput(t *testing.T) {
	in := []byte("a = 1\n")
	d, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	copy(in, "b = 2\n")
	if got := string(mustBytes(t, d)); got != "a = 1\n" {
		t.Fatalf("Bytes() = %q", got)
	}
}

func TestHeaderKey(t *testing.T) {
	for _, tc := range []struct {
		parts []string
		want  string
	}{
		{[]string{"plugins", browser}, `plugins."browser@openai-bundled"`},
		{[]string{"mcp_servers", "node_repl", "env"}, `mcp_servers.node_repl.env`},
		{[]string{"mcp_servers", "a.b"}, `mcp_servers."a.b"`},
		{[]string{"projects", project}, `projects."/Users/x/code/app"`},
		{[]string{"A-z_09"}, `A-z_09`},
		{[]string{""}, `""`},
		{[]string{`q"b\s`}, `"q\"b\\s"`},
		{[]string{"tab\tnl\n\x01\x7f"}, `"tab\tnl\n\u0001\u007F"`},
		{[]string{"日本"}, `"日本"`},
		{nil, ``},
	} {
		if got := HeaderKey(tc.parts...); got != tc.want {
			t.Errorf("HeaderKey(%q) = %s, want %s", tc.parts, got, tc.want)
		}
	}
}

func TestSetKey_ValueRendering(t *testing.T) {
	type name string
	for _, tc := range []struct {
		v    any
		want string
	}{
		{"plain", `"plain"`},
		{"it's \"q\" \\ \t\n\r\b\f\x00\x7f é", `"it's \"q\" \\ \t\n\r\b\f\u0000\u007F é"`},
		{name("typed"), `"typed"`},
		{true, `true`},
		{42, `42`},
		{int64(-7), `-7`},
		{uint8(8), `8`},
		{1.0, `1.0`},
		{2.5, `2.5`},
		{math.Inf(-1), `-inf`},
		{[]string{"a", "b"}, `["a", "b"]`},
		{[]string{}, `[]`},
		{[]any{"a", 1, true, 1.5, []int{1, 2}}, `["a", 1, true, 1.5, [1, 2]]`},
		{[]any{map[string]any{"b": 1, "a": "x"}}, `[{ a = "x", b = 1 }]`},
	} {
		d := mustParse(t, "[t]\n")
		if err := d.SetKey([]string{"t"}, "k", tc.v); err != nil {
			t.Fatalf("SetKey %#v: %v", tc.v, err)
		}
		if got, want := string(mustBytes(t, d)), "[t]\nk = "+tc.want+"\n"; got != want {
			t.Errorf("SetKey %#v:\ngot  %q\nwant %q", tc.v, got, want)
		}
	}
}

func TestSetKey_Errors(t *testing.T) {
	const in = "[mcp_servers.node_repl]\ncommand = \"node\"\n"
	for name, edit := range map[string]func(d *Doc) error{
		"map value":         func(d *Doc) error { return d.SetKey([]string{"t"}, "k", map[string]any{"a": 1}) },
		"nil value":         func(d *Doc) error { return d.SetKey([]string{"t"}, "k", nil) },
		"nil in array":      func(d *Doc) error { return d.SetKey([]string{"t"}, "k", []any{nil}) },
		"struct value":      func(d *Doc) error { return d.SetKey([]string{"t"}, "k", struct{ A int }{1}) },
		"channel":           func(d *Doc) error { return d.SetKey([]string{"t"}, "k", make(chan int)) },
		"huge uint":         func(d *Doc) error { return d.SetKey([]string{"t"}, "k", uint64(math.MaxUint64)) },
		"byte slice":        func(d *Doc) error { return d.SetKey([]string{"t"}, "k", []byte("ab")) },
		"bytes in array":    func(d *Doc) error { return d.SetKey([]string{"t"}, "k", []any{[]byte("ab")}) },
		"invalid utf-8":     func(d *Doc) error { return d.SetKey([]string{"t"}, "k", "\xff") },
		"invalid utf-8 key": func(d *Doc) error { return d.SetKey([]string{"t"}, "k\xff", 1) },
		"invalid utf-8 tbl": func(d *Doc) error { return d.SetKey([]string{"t\xff"}, "k", 1) },
		// The result would define node_repl twice: undone by re-validation.
		"redefines table": func(d *Doc) error { return d.SetKey([]string{"mcp_servers"}, "node_repl", 1) },
		"dotted into key": func(d *Doc) error { return d.SetKey([]string{"mcp_servers", "node_repl", "command"}, "x", 1) },
	} {
		d := mustParse(t, in)
		if err := edit(d); err == nil {
			t.Errorf("%s: want error", name)
		}
		wantUnchanged(t, d, in)
	}
}

func TestSetKey_EqualValueIsNoop(t *testing.T) {
	const in = "[t]\nargs = [ 'a',\n  'b' ] # keep\nn = 0x10\n"
	d := mustParse(t, in)
	if err := d.SetKey([]string{"t"}, "args", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetKey([]string{"t"}, "n", 16); err != nil {
		t.Fatal(err)
	}
	wantUnchanged(t, d, in)
}

// go-toml accepts TOML 1.1 inline tables spanning lines, with comments.
func TestSetKey_MultilineInlineTableValue(t *testing.T) {
	d := mustParse(t, "[a]\nt = {\n  b = 1, # ] [x]\n}\nk = 1\n")
	if err := d.SetKey([]string{"a"}, "t", "s"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetKey([]string{"a"}, "n", 2); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[a]\nt = \"s\"\nk = 1\nn = 2\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSetKey_QuotedKeyMatched(t *testing.T) {
	d := mustParse(t, "[t]\n\"a.b\" = 1\n'c' = 2 # c\n")
	if err := d.SetKey([]string{"t"}, "a.b", 3); err != nil {
		t.Fatal(err)
	}
	if err := d.SetKey([]string{"t"}, "c", 4); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[t]\n\"a.b\" = 3\n'c' = 4 # c\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSetKey_MissingTableAppended(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "[plugins.\"x@y\"]\nenabled = true\n"},
		{"model = \"o3\"\n", "model = \"o3\"\n\n[plugins.\"x@y\"]\nenabled = true\n"},
		{"model = \"o3\"\n\n\n", "model = \"o3\"\n\n[plugins.\"x@y\"]\nenabled = true\n"},
		{"[a]\nx = 1\n# trailing\n", "[a]\nx = 1\n# trailing\n\n[plugins.\"x@y\"]\nenabled = true\n"},
		// An implicit parent (only subtables exist) gets its own header.
		{"[plugins.\"x@y\".sub]\nz = 1\n", "[plugins.\"x@y\".sub]\nz = 1\n\n[plugins.\"x@y\"]\nenabled = true\n"},
	} {
		d := mustParse(t, tc.in)
		if err := d.SetKey([]string{"plugins", "x@y"}, "enabled", true); err != nil {
			t.Fatal(err)
		}
		if got := string(mustBytes(t, d)); got != tc.want {
			t.Errorf("SetKey into %q:\ngot  %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestSetKey_RootWithoutKeys(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "model = \"o3\"\n"},
		{"\n", "model = \"o3\"\n\n"},
		{"[a]\nx = 1\n", "model = \"o3\"\n\n[a]\nx = 1\n"},
		{"# header comment\n[a]\n", "model = \"o3\"\n\n# header comment\n[a]\n"},
		{"\n[a]\n", "model = \"o3\"\n\n[a]\n"},
	} {
		d := mustParse(t, tc.in)
		if err := d.SetKey(nil, "model", "o3"); err != nil {
			t.Fatal(err)
		}
		if got := string(mustBytes(t, d)); got != tc.want {
			t.Errorf("SetKey root into %q:\ngot  %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestNewKeysFollowIndentation(t *testing.T) {
	d := mustParse(t, "[a]\n  x = 1\n\n[b]\n\ty = 1\n")
	if err := d.SetKey([]string{"a"}, "z", 2); err != nil {
		t.Fatal(err)
	}
	if err := d.ReplaceTable([]string{"b"}, map[string]any{"y": 1, "w": 3}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[a]\n  x = 1\n  z = 2\n\n[b]\n\ty = 1\n\tw = 3\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSetKey_EmptyTableInsertsAfterHeader(t *testing.T) {
	d := mustParse(t, "[a] # note\n# about a\n\n[b]\n")
	if err := d.SetKey([]string{"a"}, "x", 1); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[a] # note\nx = 1\n# about a\n\n[b]\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestReplaceTable_MissingAppendsFreshRendering(t *testing.T) {
	d := mustParse(t, "model = \"o3\"\n")
	err := d.ReplaceTable([]string{"mcp_servers", "github"}, map[string]any{
		"url":          "https://api.example.com/mcp",
		"enabled":      true,
		"http_headers": map[string]string{"Authorization": "Bearer x"},
		"empty":        map[string]any{},
		"nested":       map[string]any{"deep": map[string]any{"k": 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `model = "o3"

[mcp_servers.github]
enabled = true
url = "https://api.example.com/mcp"

[mcp_servers.github.empty]

[mcp_servers.github.http_headers]
Authorization = "Bearer x"

[mcp_servers.github.nested]

[mcp_servers.github.nested.deep]
k = 1
`
	if got := string(mustBytes(t, d)); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// New subtables go right after the table's last key: a comment after it
// (here a section divider) is free-standing and stays above what follows.
func TestReplaceTable_NewSubtableAfterLastKey(t *testing.T) {
	d := mustParse(t, "[a]\nx = 1\n# ===== Projects =====\n\n[projects.x]\n")
	if err := d.ReplaceTable([]string{"a"}, map[string]any{"x": 1, "s": map[string]any{"k": 1}}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[a]\nx = 1\n\n[a.s]\nk = 1\n\n# ===== Projects =====\n\n[projects.x]\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

// Removing key lines tidies blank lines as RemoveTable does, and keeps a
// missing final newline missing.
func TestReplaceTable_KeyRemovalTidiesBlankLines(t *testing.T) {
	docs := []string{"mcp_servers", "docs"}
	const docsIn = "[mcp_servers.docs]\ncommand = \"npx\"\n\nstartup_timeout_sec = 30\n\n[projects.x]\n"
	for _, tc := range []struct {
		in    string
		table []string
		v     map[string]any
		want  string
	}{
		{docsIn, docs, map[string]any{"command": "npx"},
			"[mcp_servers.docs]\ncommand = \"npx\"\n\n[projects.x]\n"},
		// New keys go after the last key that stays.
		{docsIn, docs, map[string]any{"command": "npx", "enabled": true},
			"[mcp_servers.docs]\ncommand = \"npx\"\nenabled = true\n\n[projects.x]\n"},
		{"[a]\nx = 1\n\ny = 2", []string{"a"}, map[string]any{"x": 1}, "[a]\nx = 1"},
		{"[a]\nx = 1\n\ny = 2\n", []string{"a"}, map[string]any{"x": 1}, "[a]\nx = 1\n"},
		{"[a]\nx = 1\n\ny = 2\n\nz = 3\n", []string{"a"}, map[string]any{"x": 1, "z": 3}, "[a]\nx = 1\n\nz = 3\n"},
	} {
		d := mustParse(t, tc.in)
		if err := d.ReplaceTable(tc.table, tc.v); err != nil {
			t.Fatal(err)
		}
		if got := string(mustBytes(t, d)); got != tc.want {
			t.Errorf("ReplaceTable on %q:\ngot  %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestReplaceTable_EmptyMapClearsTable(t *testing.T) {
	d := mustParse(t, "[a]\nx = 1\n\n[a.sub]\ny = 2\n\n[b]\nz = 3\n")
	if err := d.ReplaceTable([]string{"a"}, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[a]\n\n[b]\nz = 3\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestReplaceTable_InlineTableValueStaysInline(t *testing.T) {
	const in = "[mcp_servers.x]\ncommand = \"npx\"\nenv = { \"API_KEY\" = \"value\" } # inline\n"
	d := mustParse(t, in)
	if err := d.ReplaceTable([]string{"mcp_servers", "x"}, map[string]any{
		"command": "npx",
		"env":     map[string]any{"API_KEY": "value"},
	}); err != nil {
		t.Fatal(err)
	}
	wantUnchanged(t, d, in)
	if err := d.ReplaceTable([]string{"mcp_servers", "x"}, map[string]any{
		"command": "npx",
		"env":     map[string]any{"API_KEY": "new", "B": "2"},
	}); err != nil {
		t.Fatal(err)
	}
	want := "[mcp_servers.x]\ncommand = \"npx\"\nenv = { API_KEY = \"new\", B = \"2\" } # inline\n"
	if got := string(mustBytes(t, d)); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestReplaceTable_ImplicitTable(t *testing.T) {
	// Only [a.env] exists; a is defined implicitly.
	const in = "[x]\ny = 1\n\n# env of a\n[a.env]\nK = \"1\"\n"
	d := mustParse(t, in)
	if err := d.ReplaceTable([]string{"a"}, map[string]any{"env": map[string]any{"K": "2"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[x]\ny = 1\n\n# env of a\n[a.env]\nK = \"2\"\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	// A scalar key needs a header, placed before the first subtable.
	if err := d.ReplaceTable([]string{"a"}, map[string]any{"cmd": "c", "env": map[string]any{"K": "2"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[x]\ny = 1\n\n[a]\ncmd = \"c\"\n\n# env of a\n[a.env]\nK = \"2\"\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestReplaceTable_ScalarReplacesSubtableAndBack(t *testing.T) {
	d := mustParse(t, "[a]\nx = 1\n\n[a.env]\nK = \"1\"\n")
	if err := d.ReplaceTable([]string{"a"}, map[string]any{"x": 1, "env": "none"}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[a]\nx = 1\nenv = \"none\"\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if err := d.ReplaceTable([]string{"a"}, map[string]any{"x": 1, "env": map[string]any{"K": "2"}}); err != nil {
		t.Fatal(err)
	}
	// An existing key line keeps its place: the map is written inline.
	if got, want := string(mustBytes(t, d)), "[a]\nx = 1\nenv = { K = \"2\" }\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestReplaceTable_Errors(t *testing.T) {
	const in = "[a]\nx = 1\n\n[[a.items]]\nn = 1\n"
	for name, edit := range map[string]func(d *Doc) error{
		"root":        func(d *Doc) error { return d.ReplaceTable(nil, map[string]any{"x": 1}) },
		"nil value":   func(d *Doc) error { return d.ReplaceTable([]string{"a"}, map[string]any{"x": nil}) },
		"array child": func(d *Doc) error { return d.ReplaceTable([]string{"a"}, map[string]any{"items": map[string]any{}}) },
		"bad key":     func(d *Doc) error { return d.ReplaceTable([]string{"a"}, map[string]any{"\xff": 1}) },
		"bad nested val": func(d *Doc) error {
			return d.ReplaceTable([]string{"b"}, map[string]any{"s": map[string]any{"k": "\xff"}})
		},
	} {
		d := mustParse(t, in)
		if err := edit(d); err == nil {
			t.Errorf("%s: want error", name)
		}
		wantUnchanged(t, d, in)
	}
	// An array of tables under the target that v does not mention is removed.
	d := mustParse(t, in)
	if err := d.ReplaceTable([]string{"a"}, map[string]any{"x": 2}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustBytes(t, d)), "[a]\nx = 2\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRemoveTable_Absent(t *testing.T) {
	const in = "[a]\nx = 1\n"
	for _, table := range [][]string{{"b"}, {"a", "x", "y"}, {"a", "b"}} {
		d := mustParse(t, in)
		if err := d.RemoveTable(table); err != nil {
			t.Errorf("RemoveTable %q: %v", table, err)
		}
		wantUnchanged(t, d, in)
	}
	d := mustParse(t, in)
	if err := d.RemoveTable(nil); err == nil {
		t.Error("RemoveTable root: want error")
	}
	if err := d.RemoveTable([]string{"a", "x"}); !errors.Is(err, ErrUnsupportedLayout) {
		t.Errorf("RemoveTable of a key: err = %v, want ErrUnsupportedLayout", err)
	}
	wantUnchanged(t, d, in)
}

func TestRemoveTable_BlankLines(t *testing.T) {
	for _, tc := range []struct {
		in    string
		table []string
		want  string
	}{
		{"[a]\nx = 1\n\n[b]\ny = 2\n", []string{"a"}, "[b]\ny = 2\n"},
		{"[a]\nx = 1\n\n[b]\ny = 2\n", []string{"b"}, "[a]\nx = 1\n"},
		{"[a]\nx = 1\n\n[b]\ny = 2\n\n", []string{"b"}, "[a]\nx = 1\n\n"},
		{"[a]\nx = 1\n\n[b]\ny = 2\n\n[c]\n", []string{"b"}, "[a]\nx = 1\n\n[c]\n"},
		{"[a]\nx = 1\n[b]\ny = 2\n[c]\n", []string{"b"}, "[a]\nx = 1\n[c]\n"},
		{"[a]\nx = 1\n\n\n[b]\ny = 2\n\n\n[c]\n", []string{"b"}, "[a]\nx = 1\n\n\n[c]\n"},
		{"[a]\n", []string{"a"}, ""},
		{"# about a\n[a]\nx = 1\n", []string{"a"}, ""},
		{"[b]\n# trailing b\n\n# about a\n[a]\nx = 1\n", []string{"a"}, "[b]\n# trailing b\n"},
		// Non-contiguous subtables are removed too; [x] keeps its place.
		{"[a]\nk = 1\n\n[x]\ny = 2\n\n[a.sub]\nz = 3\n\n[c]\n", []string{"a"}, "[x]\ny = 2\n\n[c]\n"},
		// Root keys stay.
		{"m = 1\n\n[a]\nx = 1\n", []string{"a"}, "m = 1\n"},
		// Comments between the header and the last key go with the table.
		{"[a]\n# about x\nx = 1 # same line\n# about y\ny = 2\n\n[b]\n", []string{"a"}, "[b]\n"},
		// Comments after the last key are free-standing and stay, with or
		// without a blank line after them: commented-out keys, section
		// dividers, modelines.
		{"[a]\nx = 1\n# y = 2\n\n[b]\nz = 1\n", []string{"a"}, "# y = 2\n\n[b]\nz = 1\n"},
		{"[a]\nx = 1\n\n[b]\nz = 1\n# w = 2\n", []string{"b"}, "[a]\nx = 1\n\n# w = 2\n"},
		{"[a]\n# nothing yet\n\n[b]\n", []string{"a"}, "# nothing yet\n\n[b]\n"},
		{"[a]\nx = 1\n# ===== B =====\n\n[b]\n", []string{"a"}, "# ===== B =====\n\n[b]\n"},
		{"[b]\ny = 2\n\n[a]\nx = 1\n# ===== C =====\n[c]\n", []string{"a"}, "[b]\ny = 2\n\n# ===== C =====\n[c]\n"},
		{"[a]\nx = 1\n\n# free-standing\n", []string{"a"}, "# free-standing\n"},
		{"m = 1\n\n[a]\nx = 1\n\n# vim: ft=toml\n", []string{"a"}, "m = 1\n\n# vim: ft=toml\n"},
		{"m = 1\n\n[a]\nx = 1\n# vim: ft=toml\n", []string{"a"}, "m = 1\n\n# vim: ft=toml\n"},
		// A free-standing comment between two removed blocks stays too; a
		// comment attached to the second header goes with it.
		{"[a]\nx = 1\n\n# free\n\n[a.sub]\ny = 2\n\n[c]\n", []string{"a"}, "# free\n\n[c]\n"},
		{"[a]\nx = 1\n# free\n\n[a.sub]\ny = 2\n", []string{"a"}, "# free\n"},
		{"[a]\nx = 1\n# about sub\n[a.sub]\ny = 2\n\n[c]\n", []string{"a"}, "[c]\n"},
		// Comments touching the next header belong to it.
		{"[a]\nx = 1\n# about b\n[b]\n", []string{"a"}, "# about b\n[b]\n"},
	} {
		d := mustParse(t, tc.in)
		if err := d.RemoveTable(tc.table); err != nil {
			t.Fatal(err)
		}
		if got := string(mustBytes(t, d)); got != tc.want {
			t.Errorf("RemoveTable %q from %q:\ngot  %q\nwant %q", tc.table, tc.in, got, tc.want)
		}
	}
}

func TestDoc_InvalidStateRestored(t *testing.T) {
	const in = "[a]\nx = 1\n"
	d := mustParse(t, in)
	err := d.apply("test", func(text string) (string, error) {
		return text + "[a]\n", nil // defines [a] twice
	})
	if err == nil {
		t.Fatal("want error for an edit that breaks the document")
	}
	wantUnchanged(t, d, in)
	err = d.apply("test", func(string) (string, error) {
		return "garbage", errors.New("boom")
	})
	if err == nil {
		t.Fatal("want error from a failing edit")
	}
	wantUnchanged(t, d, in)
	// Bytes re-validates too.
	d.text = "[a]\n[a]\n"
	if _, err := d.Bytes(); err == nil {
		t.Fatal("Bytes of an invalid document: want error")
	}
}

// --- Fuzzing ----------------------------------------------------------------

var fuzzRepros = []string{
	"",
	"a = 1",
	"[a]\nb.c = 1\n",
	"a = { b = 1 }\n",
	"[[a]]\nx = 1\n[a.b]\ny = 2\n",
	"[a.b]\nx = 1\n[a]\ny = 2\n",
	"x = \"\"\"\n[a]\n\"\"\"\n[a]\n",
	"[a]\r\nx = 1\r\n",
	"# c\n\n[a] # h\nx = [\n 1, # ]\n]\n\n\n[b]\n",
}

var fuzzPaths = []string{
	"",
	"plugins|browser@openai-bundled",
	"mcp_servers|node_repl",
	"mcp_servers|node_repl|env",
	"mcp_servers|a.b",
	"mcp_servers",
	"projects|/Users/x/code/app",
	"profiles",
	"a",
	"a|b",
}

// splitPath turns "a|b" into a table path; "" is the root table.
func splitPath(p string) []string {
	if p == "" {
		return nil
	}
	return strings.Split(p, "|")
}

func addFuzzSeeds(f *testing.F, add func(in []byte, path string)) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.input.toml"))
	if err != nil {
		f.Fatal(err)
	}
	var inputs [][]byte
	for _, p := range files {
		b, err := os.ReadFile(p) //nolint:gosec // G304: fixed test fixtures
		if err != nil {
			f.Fatal(err)
		}
		inputs = append(inputs, b)
	}
	for _, s := range fuzzRepros {
		inputs = append(inputs, []byte(s))
	}
	for _, in := range inputs {
		for _, p := range fuzzPaths {
			add(in, p)
		}
	}
}

func fuzzValue(kind uint8, s string) any {
	switch kind % 7 {
	case 0:
		return s
	case 1:
		return len(s)
	case 2:
		return []string{s, s}
	case 3:
		return []any{s, 1.5, true, []any{}}
	case 4:
		return kind%2 == 0
	case 5:
		return map[string]any{s: 1} // rejected by SetKey
	default:
		return []any{map[string]any{s: s}}
	}
}

// fuzzParse parses in, failing if Parse rejects a document go-toml accepts
// (a scanner bug would otherwise hide behind the early return).
func fuzzParse(t *testing.T, in []byte) *Doc {
	t.Helper()
	d, err := Parse(in)
	if err != nil {
		var m map[string]any
		if toml.Unmarshal(in, &m) == nil {
			t.Fatalf("Parse rejects valid TOML: %v\nin %q", err, in)
		}
		return nil
	}
	return d
}

// fuzzCheckEdit checks the invariants every edit must keep: Bytes always
// re-validates, a failed edit leaves the document unchanged, and a
// successful one produces a document that Parse accepts again.
func fuzzCheckEdit(t *testing.T, d *Doc, in []byte, err error) ([]byte, bool) {
	t.Helper()
	out, berr := d.Bytes()
	if berr != nil {
		t.Fatalf("Bytes after edit (err %v) does not validate: %v\nin %q", err, berr, in)
	}
	if err != nil {
		if !bytes.Equal(out, in) {
			t.Fatalf("failed edit changed the document:\nin  %q\nout %q", in, out)
		}
		return out, false
	}
	if _, perr := Parse(out); perr != nil {
		t.Fatalf("output no longer parses: %v\nin  %q\nout %q", perr, in, out)
	}
	return out, true
}

// setIn stores v at path in a decoded document, creating tables. It
// reports false if a step is not a table.
func setIn(m map[string]any, path []string, v any) bool {
	for _, p := range path[:len(path)-1] {
		next, ok := m[p]
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		if m, ok = next.(map[string]any); !ok {
			return false
		}
	}
	m[path[len(path)-1]] = v
	return true
}

// prune drops empty tables, which a header-less document cannot express.
func prune(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, x := range m {
		x = prune(x)
		if mm, ok := x.(map[string]any); ok && len(mm) == 0 {
			continue
		}
		out[k] = x
	}
	return out
}

func FuzzSetKey(f *testing.F) {
	addFuzzSeeds(f, func(in []byte, path string) {
		f.Add(in, path, "enabled", uint8(4), "x")
		f.Add(in, path, "a.b", uint8(0), "q\"é\n")
	})
	f.Fuzz(func(t *testing.T, in []byte, path, key string, kind uint8, s string) {
		d := fuzzParse(t, in)
		if d == nil {
			return
		}
		table, v := splitPath(path), fuzzValue(kind, s)
		err := d.SetKey(table, key, v)
		out, ok := fuzzCheckEdit(t, d, in, err)
		if !ok {
			return
		}
		want := decode(t, in)
		if !setIn(want, append(table[:len(table):len(table)], key), normalize(t, v)) {
			t.Fatalf("SetKey %q %q succeeded through a non-table\nin %q", table, key, in)
		}
		if got := decode(t, out); !reflect.DeepEqual(got, want) {
			t.Fatalf("SetKey %q %q = %#v changed more than the key\nin  %q\nout %q", table, key, v, in, out)
		}
	})
}

func FuzzRemoveTable(f *testing.F) {
	addFuzzSeeds(f, func(in []byte, path string) { f.Add(in, path) })
	f.Fuzz(func(t *testing.T, in []byte, path string) {
		d := fuzzParse(t, in)
		if d == nil {
			return
		}
		table := splitPath(path)
		err := d.RemoveTable(table)
		out, ok := fuzzCheckEdit(t, d, in, err)
		if !ok {
			return
		}
		want := decode(t, in)
		if parent, ok := at(want, table[:len(table)-1]...); ok {
			if pm, ok := parent.(map[string]any); ok {
				delete(pm, table[len(table)-1])
			}
		}
		if got := decode(t, out); !reflect.DeepEqual(prune(got), prune(want)) {
			t.Fatalf("RemoveTable %q changed more than the table\nin  %q\nout %q", table, in, out)
		}
	})
}

func fuzzTable(kind uint8, s string) map[string]any {
	switch kind % 4 {
	case 0:
		return map[string]any{"command": s, "args": []string{s}, "env": map[string]any{s: s}}
	case 1:
		return map[string]any{}
	case 2:
		return map[string]any{s: map[string]any{s: map[string]any{}}, "n": len(s)}
	default:
		return map[string]any{"enabled": true, s: []any{s}}
	}
}

func FuzzReplaceTable(f *testing.F) {
	addFuzzSeeds(f, func(in []byte, path string) {
		f.Add(in, path, uint8(0), "K")
		f.Add(in, path, uint8(2), "a.b")
	})
	f.Fuzz(func(t *testing.T, in []byte, path string, kind uint8, s string) {
		d := fuzzParse(t, in)
		if d == nil {
			return
		}
		table, v := splitPath(path), fuzzTable(kind, s)
		err := d.ReplaceTable(table, v)
		out, ok := fuzzCheckEdit(t, d, in, err)
		if !ok {
			return
		}
		want := decode(t, in)
		if !setIn(want, table, normalize(t, v)) {
			t.Fatalf("ReplaceTable %q succeeded through a non-table\nin %q", table, in)
		}
		if got := decode(t, out); !reflect.DeepEqual(prune(got), prune(want)) {
			t.Fatalf("ReplaceTable %q = %#v: unexpected result\nin  %q\nout %q", table, v, in, out)
		}
	})
}
