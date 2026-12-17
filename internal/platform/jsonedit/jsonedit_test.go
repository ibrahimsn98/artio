package jsonedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tailscale/hujson"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden from the current output")

// readInput returns testdata/<name>.input.json or testdata/<name>.input.jsonc.
func readInput(t *testing.T, name string) []byte {
	t.Helper()
	for _, ext := range []string{".input.json", ".input.jsonc"} {
		b, err := os.ReadFile(filepath.Join("testdata", name+ext)) //nolint:gosec // G304: fixed test fixtures
		if err == nil {
			return b
		}
		if !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	t.Fatalf("no input fixture for %q", name)
	return nil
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
	out = d.Bytes()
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

type server struct {
	Type    string   `json:"type,omitempty"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	URL     string   `json:"url,omitempty"`
}

// --- Golden tests -----------------------------------------------------------

func TestSet_InsertNestedPreservesFormatting(t *testing.T) {
	runGolden(t, "insert", func(d *Doc) error {
		return d.Set("/mcpServers/new", map[string]any{"command": "x"})
	})
}

func TestSet_InsertIntoEmptyObject(t *testing.T) {
	runGolden(t, "insert_empty", func(d *Doc) error {
		return d.Set("/mcpServers/github", server{Command: "npx", Args: []string{"-y", "server"}})
	})
}

func TestSet_InsertInlineSingleLineParent(t *testing.T) {
	runGolden(t, "insert_inline", func(d *Doc) error {
		if err := d.Set("/env/B", "2"); err != nil {
			return err
		}
		return d.Set("/env/C", map[string]any{"x": []int{1, 2}})
	})
}

func TestSet_InsertMinifiedKeepsSeparators(t *testing.T) {
	runGolden(t, "insert_minified", func(d *Doc) error {
		if err := d.Set("/b/d", map[string]any{"k": []string{"v", "w"}}); err != nil {
			return err
		}
		return d.Set("/e", "f")
	})
}

func TestSet_ReplaceKeepsSiblings(t *testing.T) {
	setGithub := func(d *Doc) error {
		return d.Set("/mcpServers/github", server{Command: "docker", Args: []string{"run", "ghcr.io/github/github-mcp-server"}})
	}
	setModel := func(d *Doc) error { return d.Set("/model", "opus") }
	runGolden(t, "replace", func(d *Doc) error {
		if err := setGithub(d); err != nil {
			return err
		}
		return setModel(d)
	})
	// Each replacement changes only its own value; key, comments and
	// siblings stay byte-identical.
	in := readInput(t, "replace")
	for _, tc := range []struct {
		edit    func(*Doc) error
		rm, add []string
	}{
		{setGithub,
			[]string{`      "command": "npx",`, `      "args": ["-y", "@modelcontextprotocol/server-github"]`},
			[]string{`      "command": "docker",`, `      "args": [`, `        "run",`, `        "ghcr.io/github/github-mcp-server"`, `      ]`}},
		{setModel,
			[]string{`  "model": "sonnet" // default model`},
			[]string{`  "model": "opus" // default model`}},
	} {
		d, err := Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if err := tc.edit(d); err != nil {
			t.Fatal(err)
		}
		wantLines(t, in, d.Bytes(), tc.rm, tc.add)
	}
}

func TestRemove_LastMemberNoTrailingComma(t *testing.T) {
	runGolden(t, "remove_last", func(d *Doc) error {
		if err := d.Remove("/mcpServers/b"); err != nil {
			return err
		}
		return d.Remove("/model")
	})
}

func TestRemove_MiddleMember(t *testing.T) {
	in, out := runGolden(t, "remove_middle", func(d *Doc) error {
		return d.Remove("/mcpServers/b")
	})
	wantLines(t, in, out, []string{
		`    "b": {`,
		`      "command": "y",`,
		`      "args": [`,
		`        "--flag"`,
		`      ]`,
		`    },`,
	}, nil)
}

func TestRemove_KeepsStandaloneComments(t *testing.T) {
	runGolden(t, "remove_comments", func(d *Doc) error {
		if err := d.Remove("/mcpServers/b"); err != nil {
			return err
		}
		return d.Remove("/mcpServers/d")
	})
}

func TestRemove_OnlyMemberLeavesEmptyObject(t *testing.T) {
	runGolden(t, "remove_only", func(d *Doc) error {
		return d.Remove("/mcpServers/a")
	})
}

func TestSet_TabIndentedFile(t *testing.T) {
	runGolden(t, "insert_tab", func(d *Doc) error {
		return d.Set("/mcpServers/new", server{Command: "x", Args: []string{"a"}})
	})
}

func TestSet_FourSpaceFileAndMissingParents(t *testing.T) {
	runGolden(t, "insert_4space", func(d *Doc) error {
		if err := d.Set("/mcpServers/new", map[string]any{"command": "x"}); err != nil {
			return err
		}
		return d.Set("/permissions/allow", []string{"Bash(ls)"})
	})
}

func TestJSONC_TrailingCommas(t *testing.T) {
	runGolden(t, "jsonc_trailing_commas", func(d *Doc) error {
		if err := d.Remove("/mcp/b"); err != nil {
			return err
		}
		return d.Set("/mcp/c", map[string]any{"type": "local"})
	})
}

func TestSet_NoHTMLEscapingAndUnicode(t *testing.T) {
	runGolden(t, "escaping", func(d *Doc) error {
		if err := d.Set("/mcpServers/remote", map[string]any{
			"url":         "https://example.com/mcp?a=1&b=<2>",
			"description": `résumé 日本語 "quoted"`,
		}); err != nil {
			return err
		}
		return d.Set(Pointer("mcpServers", "a&b/é"), true)
	})
}

const claudeProject = "/Users/me/code/app"

func TestSet_ClaudeJSONDeepInsertTouchesOneMember(t *testing.T) {
	in, out := runGolden(t, "claude_json", func(d *Doc) error {
		return d.Set(Pointer("projects", claudeProject, "mcpServers", "linear"),
			server{Type: "http", URL: "https://mcp.linear.app/mcp?team=a&b=<c>"})
	})
	// The prefix/suffix diff aligns the previous member's closing brace
	// with the new member's, so the change reads as four added lines.
	wantLines(t, in, out, nil, []string{
		`        },`,
		`        "linear": {`,
		`          "type": "http",`,
		`          "url": "https://mcp.linear.app/mcp?team=a&b=<c>"`,
	})
}

func TestSet_ClaudeJSONDeepReplaceTouchesOneLine(t *testing.T) {
	in := readInput(t, "claude_json")
	d, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Set(Pointer("projects", claudeProject, "hasTrustDialogAccepted"), true); err != nil {
		t.Fatal(err)
	}
	wantLines(t, in, d.Bytes(),
		[]string{`      "hasTrustDialogAccepted": false,`},
		[]string{`      "hasTrustDialogAccepted": true,`})
}

func TestSet_ClaudeJSONDeepRemoveTouchesOneMember(t *testing.T) {
	in := readInput(t, "claude_json")
	d, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Remove(Pointer("projects", "/Users/me/code/other", "mcpServers", "sentry")); err != nil {
		t.Fatal(err)
	}
	wantLines(t, in, d.Bytes(), []string{
		`        "sentry": {`,
		`          "type": "sse",`,
		`          "url": "https://mcp.sentry.dev/sse"`,
		`        },`,
	}, nil)
}

// --- Behaviour tests --------------------------------------------------------

func TestParse_RoundTripsFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.input.json*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // G304: fixed test fixtures
		if err != nil {
			t.Fatal(err)
		}
		d, err := Parse(b)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if got := d.Bytes(); !bytes.Equal(got, b) {
			t.Errorf("%s: Bytes() after Parse differs from input", f)
		}
	}
}

func TestParse_Invalid(t *testing.T) {
	for _, in := range []string{``, `   `, `{`, `{"a": }`, `{"a": 1} x`, `{"a" 1}`, `// only a comment`, `{'a': 1}`} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("Parse(%q): want error", in)
		}
	}
}

func TestParse_DoesNotAliasInput(t *testing.T) {
	in := []byte(`{"a": "b"}`)
	d, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	copy(in, `{"x": "y"}`)
	if got := string(d.Bytes()); got != `{"a": "b"}` {
		t.Fatalf("Bytes() = %s", got)
	}
}

func TestPointer_EscapesSlash(t *testing.T) {
	if got := Pointer("mcpServers", "a/b"); got != "/mcpServers/a~1b" {
		t.Fatalf("got %q", got)
	}
	if got := Pointer("a~b", "~1"); got != "/a~0b/~01" {
		t.Fatalf("got %q", got)
	}
	if got := Pointer(); got != "" {
		t.Fatalf("root pointer = %q", got)
	}
}

func TestPointer_RoundTripsThroughDoc(t *testing.T) {
	d := mustParse(t, "{}")
	names := []string{"a/b", "x~y", "~1", "/", "", "a.b", "../etc"}
	for _, n := range names {
		if err := d.Set(Pointer("m", n), n); err != nil {
			t.Fatalf("Set %q: %v", n, err)
		}
	}
	for _, n := range names {
		var got string
		ok, err := d.Get(Pointer("m", n), &got)
		if err != nil || !ok || got != n {
			t.Fatalf("Get %q = %q, %v, %v", n, got, ok, err)
		}
	}
	var all map[string]string
	if _, err := d.Get("/m", &all); err != nil || len(all) != len(names) {
		t.Fatalf("Get /m = %v, %v", all, err)
	}
}

func TestGet(t *testing.T) {
	d := mustParse(t, `{
  // comment
  "mcpServers": {
    "a": {"command": "x", /* inline */ "args": ["1",],}, // trailing
  },
  "n": 3,
  "s": "a&b<c>"
}`)
	var srv server
	ok, err := d.Get("/mcpServers/a", &srv)
	if err != nil || !ok || srv.Command != "x" || len(srv.Args) != 1 || srv.Args[0] != "1" {
		t.Fatalf("Get server = %+v, %v, %v", srv, ok, err)
	}
	var raw json.RawMessage
	if ok, err := d.Get("/mcpServers", &raw); err != nil || !ok {
		t.Fatalf("Get raw: %v %v", ok, err)
	}
	if bytes.Contains(raw, []byte("/")) || !json.Valid(raw) {
		t.Fatalf("comments leaked into Get output: %s", raw)
	}
	var n int
	if ok, err := d.Get("/n", &n); err != nil || !ok || n != 3 {
		t.Fatalf("Get /n = %d %v %v", n, ok, err)
	}
	var s string
	if ok, err := d.Get("/s", &s); err != nil || !ok || s != "a&b<c>" {
		t.Fatalf("Get /s = %q %v %v", s, ok, err)
	}
	var root map[string]any
	if ok, err := d.Get("", &root); err != nil || !ok || len(root) != 3 {
		t.Fatalf("Get root = %v %v %v", root, ok, err)
	}
	for _, ptr := range []string{"/missing", "/mcpServers/missing", "/missing/deeper/still"} {
		var v any
		if ok, err := d.Get(ptr, &v); ok || err != nil {
			t.Errorf("Get %s = %v, %v; want false, nil", ptr, ok, err)
		}
	}
	var v any
	for _, ptr := range []string{"/n/x", "/s/x", "/mcpServers/a/args/0", "no-slash", "/bad~2escape", "/bad~"} {
		if _, err := d.Get(ptr, &v); err == nil {
			t.Errorf("Get %s: want error", ptr)
		}
	}
	if _, err := d.Get("/n", &s); err == nil {
		t.Error("Get number into string: want decode error")
	}
}

// Names follow encoding/json: pointers must be valid UTF-8, and a raw
// invalid byte in a file's key reads as U+FFFD.
func TestPointer_UTF8(t *testing.T) {
	d := mustParse(t, "{\"k\xa1\": 1}")
	if err := d.Set("/\xa1", 1); err == nil {
		t.Error("Set with invalid UTF-8 pointer: want error")
	}
	var n int
	if ok, err := d.Get("/k\ufffd", &n); err != nil || !ok || n != 1 {
		t.Fatalf("Get /k\\ufffd = %d %v %v", n, ok, err)
	}
	if err := d.Remove("/k\ufffd"); err != nil || string(d.Bytes()) != "{}" {
		t.Fatalf("Remove: %v %q", err, d.Bytes())
	}
}

func TestGet_DuplicateKeysLastWins(t *testing.T) {
	d := mustParse(t, `{"a": 1, "a": 2}`)
	var n int
	if ok, err := d.Get("/a", &n); err != nil || !ok || n != 2 {
		t.Fatalf("Get = %d %v %v", n, ok, err)
	}
}

func TestSet_Errors(t *testing.T) {
	const in = `{"arr": [1], "s": "x", "o": {}}`
	for _, ptr := range []string{"", "/arr/0", "/arr/x", "/s/x", "/s/x/y", "no-slash", "/o/bad~2"} {
		d := mustParse(t, in)
		if err := d.Set(ptr, 1); err == nil {
			t.Errorf("Set %q: want error", ptr)
		}
		if got := string(d.Bytes()); got != in {
			t.Errorf("Set %q changed the document on error: %s", ptr, got)
		}
	}
	d := mustParse(t, in)
	if err := d.Set("/o/ch", make(chan int)); err == nil {
		t.Error("Set unmarshalable value: want error")
	}
	if got := string(d.Bytes()); got != in {
		t.Errorf("failed Set changed the document: %s", got)
	}
	if err := mustParse(t, `[1, 2]`).Set("/a", 1); err == nil {
		t.Error("Set into array root: want error")
	}
}

func TestSet_ReplaceIdenticalValueIsNoop(t *testing.T) {
	in := `{
  "mcpServers": {
    "a": {"command": "x", "args": ["1", "2"]} // keep this exact formatting
  }
}
`
	d := mustParse(t, in)
	if err := d.Set("/mcpServers/a", map[string]any{"args": []string{"1", "2"}, "command": "x"}); err != nil {
		t.Fatal(err)
	}
	if got := string(d.Bytes()); got != in {
		t.Fatalf("identical Set rewrote the value:\n%s", got)
	}
}

func TestSet_ReplaceScalarInPlace(t *testing.T) {
	d := mustParse(t, "{\n  \"a\": 1, // one\n  \"b\":   true\n}")
	if err := d.Set("/b", false); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("/a", 2); err != nil {
		t.Fatal(err)
	}
	if got, want := string(d.Bytes()), "{\n  \"a\": 2, // one\n  \"b\":   false\n}"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSet_EmptyRootObject(t *testing.T) {
	for in, want := range map[string]string{
		"{}\n":   "{\n  \"a\": {\n    \"b\": 1\n  }\n}\n",
		"{}":     "{\n  \"a\": {\n    \"b\": 1\n  }\n}",
		"{ }\n":  "{\n  \"a\": {\n    \"b\": 1\n  }\n}\n",
		"{\n}\n": "{\n  \"a\": {\n    \"b\": 1\n  }\n}\n",
	} {
		d := mustParse(t, in)
		if err := d.Set("/a/b", 1); err != nil {
			t.Fatal(err)
		}
		if got := string(d.Bytes()); got != want {
			t.Errorf("Set into %q:\ngot  %q\nwant %q", in, got, want)
		}
	}
}

func TestSet_EmptyObjectWithCommentKeepsComment(t *testing.T) {
	d := mustParse(t, "{\n  \"mcp\": {\n    // add servers here\n  }\n}\n")
	if err := d.Set("/mcp/a", 1); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"mcp\": {\n    // add servers here\n    \"a\": 1\n  }\n}\n"
	if got := string(d.Bytes()); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSet_EmptyObjectInsideSingleLineParentStaysInline(t *testing.T) {
	d := mustParse(t, `{"a": 1, "m": {}}`)
	if err := d.Set("/m/x", []int{1}); err != nil {
		t.Fatal(err)
	}
	if got, want := string(d.Bytes()), `{"a": 1, "m": {"x": [1]}}`; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestSet_AfterTrailingLineComment(t *testing.T) {
	d := mustParse(t, "{\n  \"a\": 1 // last\n}\n")
	if err := d.Set("/b", 2); err != nil {
		t.Fatal(err)
	}
	if got, want := string(d.Bytes()), "{\n  \"a\": 1, // last\n  \"b\": 2\n}\n"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSet_CRLF(t *testing.T) {
	d := mustParse(t, "{\r\n  \"a\": 1\r\n}\r\n")
	if err := d.Set("/b", map[string]int{"x": 1}); err != nil {
		t.Fatal(err)
	}
	want := "{\r\n  \"a\": 1,\r\n  \"b\": {\r\n    \"x\": 1\r\n  }\r\n}\r\n"
	if got := string(d.Bytes()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if err := d.Remove("/a"); err != nil {
		t.Fatal(err)
	}
	want = "{\r\n  \"b\": {\r\n    \"x\": 1\r\n  }\r\n}\r\n"
	if got := string(d.Bytes()); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestBytes_PreservesTrailingNewline(t *testing.T) {
	for _, in := range []string{"{\n  \"a\": 1\n}\n", "{\n  \"a\": 1\n}", "{\n  \"a\": 1\n}\n\n"} {
		d := mustParse(t, in)
		if err := d.Set("/b", 2); err != nil {
			t.Fatal(err)
		}
		if err := d.Remove("/a"); err != nil {
			t.Fatal(err)
		}
		suffix := in[strings.LastIndexByte(in, '}'):]
		if got := string(d.Bytes()); !strings.HasSuffix(got, suffix) || strings.HasSuffix(got, suffix+"\n") {
			t.Errorf("input %q: output %q lost its EOF bytes %q", in, got, suffix)
		}
	}
}

func TestRemove_Absent(t *testing.T) {
	const in = "{\n  \"a\": {\n    \"b\": 1\n  }\n}\n"
	for _, ptr := range []string{"/x", "/a/x", "/x/y/z"} {
		d := mustParse(t, in)
		if err := d.Remove(ptr); err != nil {
			t.Errorf("Remove %s: %v", ptr, err)
		}
		if got := string(d.Bytes()); got != in {
			t.Errorf("Remove %s changed the document: %s", ptr, got)
		}
	}
}

func TestRemove_Errors(t *testing.T) {
	const in = `{"arr": [1], "s": "x"}`
	for _, ptr := range []string{"", "/arr/0", "/s/x", "no-slash"} {
		d := mustParse(t, in)
		if err := d.Remove(ptr); err == nil {
			t.Errorf("Remove %q: want error", ptr)
		}
		if got := string(d.Bytes()); got != in {
			t.Errorf("Remove %q changed the document on error: %s", ptr, got)
		}
	}
}

func TestRemove_Inline(t *testing.T) {
	for _, tc := range []struct{ in, ptr, want string }{
		{`{"a": 1, "b": 2, "c": 3}`, "/b", `{"a": 1, "c": 3}`},
		{`{"a": 1, "b": 2, "c": 3}`, "/a", `{"b": 2, "c": 3}`},
		{`{"a": 1, "b": 2, "c": 3}`, "/c", `{"a": 1, "b": 2}`},
		{`{ "a": 1, "b": 2 }`, "/b", `{ "a": 1 }`},
		{`{ "a": 1 }`, "/a", `{}`},
		{`{"a": 1, "b": 2,}`, "/b", `{"a": 1,}`},
		{`{"a": 1 /* x */, "b": 2}`, "/b", `{"a": 1 /* x */}`},
		{"{\n  \"a\": 1,\n  \"b\": 2}", "/b", "{\n  \"a\": 1}"},
		{"{\n  \"a\": 1, \"b\": 2\n}", "/a", "{\n  \"b\": 2\n}"},
	} {
		d := mustParse(t, tc.in)
		if err := d.Remove(tc.ptr); err != nil {
			t.Fatal(err)
		}
		if got := string(d.Bytes()); got != tc.want {
			t.Errorf("Remove %s from %q:\ngot  %q\nwant %q", tc.ptr, tc.in, got, tc.want)
		}
	}
}

func TestRemove_DuplicateKeysAllRemoved(t *testing.T) {
	d := mustParse(t, "{\n  \"a\": 1,\n  \"b\": 2,\n  \"a\": 3\n}")
	if err := d.Remove("/a"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(d.Bytes()), "{\n  \"b\": 2\n}"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDetectIndent(t *testing.T) {
	for in, want := range map[string]string{
		"{\n  \"a\": 1\n}":                    "  ",
		"{\n    \"a\": 1\n}":                  "    ",
		"{\n\t\"a\": 1\n}":                    "\t",
		"{\"a\": 1}":                          "  ",
		"{\"a\": {\n      \"b\": 1}}":         "   ",
		"{\n    // c\n    \"a\": 1\n}":        "    ",
		"[\n   1\n]":                          "   ",
		"/* a\n * b\n */\n{\n    \"a\": 1\n}": "    ",
	} {
		d := mustParse(t, in)
		if d.indent != want {
			t.Errorf("indent of %q = %q, want %q", in, d.indent, want)
		}
	}
}

// Removing a last member whose closing brace shares its line must not let a
// line comment before it swallow the brace.
func TestRemove_LastMemberAfterLineCommentKeepsBrace(t *testing.T) {
	for _, tc := range []struct{ in, ptr, want string }{
		{"{ // header\n  \"a\": 1}", "/a",
			"{ // header\n}"},
		{"{\n  \"env\": {\n    \"A\": \"1\",\n    // the token\n    \"B\": \"2\"}\n}\n", "/env/B",
			"{\n  \"env\": {\n    \"A\": \"1\"\n    // the token\n  }\n}\n"},
		{"{\n  \"a\": 1, // note\n  \"b\": 2}", "/b",
			"{\n  \"a\": 1 // note\n}"},
		{"{\r\n  \"a\": 1, // note\r\n  \"b\": 2}", "/b",
			"{\r\n  \"a\": 1 // note\r\n}"},
		{"{\r\n  \"env\": {\r\n    \"A\": \"1\",\r\n    // the token\r\n    \"B\": \"2\"}\r\n}\r\n", "/env/B",
			"{\r\n  \"env\": {\r\n    \"A\": \"1\"\r\n    // the token\r\n  }\r\n}\r\n"},
		{"{\n  \"a\": 1,\n  // doc\n  \"b\": 2,}", "/b",
			"{\n  \"a\": 1,\n  // doc\n}"},
		{"{\n  \"a\": 1,\n  /* doc */\n  \"b\": 2 /* same line */}", "/b",
			"{\n  \"a\": 1\n  /* doc */\n}"},
	} {
		d := mustParse(t, tc.in)
		if err := d.Remove(tc.ptr); err != nil {
			t.Fatalf("Remove %s from %q: %v", tc.ptr, tc.in, err)
		}
		got := d.Bytes()
		if _, err := Parse(got); err != nil {
			t.Errorf("Remove %s from %q produced unparseable output %q: %v", tc.ptr, tc.in, got, err)
		}
		if string(got) != tc.want {
			t.Errorf("Remove %s from %q:\ngot  %q\nwant %q", tc.ptr, tc.in, got, tc.want)
		}
	}
}

// An edit that would leave the document unparseable is undone and reported.
func TestEdit_InvalidResultRestoresDocument(t *testing.T) {
	const in = "{\n  \"a\": {\n    \"x\": 1\n  },\n  \"b\": 2\n}\n"
	d := mustParse(t, in)
	obj := d.root.Value.(*hujson.Object).Members[0].Value.Value.(*hujson.Object)
	err := d.edit(obj, func() error {
		obj.Members = obj.Members[:0]
		obj.AfterExtra = hujson.Extra(" // swallows the brace")
		return nil
	})
	if err == nil {
		t.Fatal("want error for an edit that breaks the document")
	}
	if got := string(d.Bytes()); got != in {
		t.Fatalf("document not restored:\n%s", got)
	}
	// A failing edit function is undone too.
	err = d.edit(obj, func() error {
		obj.Members = append(obj.Members, obj.Members[0])
		return errors.New("boom")
	})
	if err == nil || string(d.Bytes()) != in {
		t.Fatalf("failed edit not undone: %v\n%s", err, d.Bytes())
	}
}

// --- Fuzzing ----------------------------------------------------------------

var fuzzRepros = []string{
	"{ // header\n  \"a\": 1}",
	"{\n  \"env\": {\n    \"A\": \"1\",\n    // the token\n    \"B\": \"2\"}\n}\n",
	"{\n  \"a\": 1, // note\n  \"b\": 2}",
	"{\r\n  \"a\": 1, // note\r\n  \"b\": 2}",
	"{\n  \"a\": 1,\n  // doc\n  \"b\": 2,}",
	"{\"a\": 1 /* x */, \"b\": [1, {\"c\": 2}],}",
	"{}",
}

var fuzzPointers = []string{"/a", "/b", "/env/B", "/mcpServers/old", "/mcpServers/b", "/mcp/b", "/x/y", "/a~1b", "/"}

func addFuzzSeeds(f *testing.F, add func(in []byte, ptr string)) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.input.json*"))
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
		for _, p := range fuzzPointers {
			add(in, p)
		}
	}
}

// decoded returns b, a JSON or JSONC document, decoded as plain JSON.
func decoded(t *testing.T, b []byte) any {
	t.Helper()
	v, err := hujson.Parse(b)
	if err != nil {
		t.Fatalf("parse: %v\n%q", err, b)
	}
	return decodeJSON(t, standard(v))
}

func decodeJSON(t *testing.T, b []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode: %v\n%q", err, b)
	}
	return v
}

// applyPath sets (or, with v == nil and remove, deletes) toks in a decoded
// document, creating missing objects. It reports false if a step is not an
// object.
func applyPath(root any, toks []string, v any, remove bool) bool {
	cur, ok := root.(map[string]any)
	if !ok {
		return false
	}
	for _, tok := range toks[:len(toks)-1] {
		next, exists := cur[tok]
		if !exists {
			if remove {
				return true
			}
			next = map[string]any{}
			cur[tok] = next
		}
		if cur, ok = next.(map[string]any); !ok {
			return false
		}
	}
	if remove {
		delete(cur, toks[len(toks)-1])
	} else {
		cur[toks[len(toks)-1]] = v
	}
	return true
}

func FuzzRemove(f *testing.F) {
	addFuzzSeeds(f, func(in []byte, ptr string) { f.Add(in, ptr) })
	f.Fuzz(func(t *testing.T, in []byte, ptr string) {
		d, err := Parse(in)
		if err != nil {
			return
		}
		err = d.Remove(ptr)
		out := d.Bytes()
		if err != nil {
			if !bytes.Equal(out, in) {
				t.Fatalf("failed Remove changed the document:\n%q\n%q", in, out)
			}
			if toks, perr := parsePointer(ptr); perr == nil && len(toks) > 0 && applyPath(decoded(t, in), toks, nil, true) {
				t.Fatalf("Remove %q failed on a valid path: %v\nin %q", ptr, err, in)
			}
			return
		}
		if _, perr := Parse(out); perr != nil {
			t.Fatalf("Remove %q made the document unparseable: %v\nin  %q\nout %q", ptr, perr, in, out)
		}
		var v any
		if ok, gerr := d.Get(ptr, &v); ok || gerr != nil {
			t.Fatalf("Remove %q: still present (%v, %v)\nout %q", ptr, ok, gerr, out)
		}
		toks, _ := parsePointer(ptr)
		want := decoded(t, in)
		if !applyPath(want, toks, nil, true) {
			t.Fatalf("Remove %q succeeded through a non-object\nin %q", ptr, in)
		}
		if got := decoded(t, out); !reflect.DeepEqual(got, want) {
			t.Fatalf("Remove %q changed more than the member\nin  %q\nout %q", ptr, in, out)
		}
	})
}

func fuzzValue(kind uint8, s string) any {
	switch kind % 6 {
	case 0:
		return s
	case 1:
		return map[string]any{s: []any{s, 1.5, true, nil}}
	case 2:
		return []string{s, s}
	case 3:
		return map[string]any{}
	case 4:
		return []any{}
	default:
		return len(s)
	}
}

func FuzzSet(f *testing.F) {
	addFuzzSeeds(f, func(in []byte, ptr string) {
		f.Add(in, ptr, uint8(0), "x&<y>é")
		f.Add(in, ptr, uint8(1), "k")
	})
	f.Fuzz(func(t *testing.T, in []byte, ptr string, kind uint8, s string) {
		d, err := Parse(in)
		if err != nil {
			return
		}
		v := fuzzValue(kind, s)
		err = d.Set(ptr, v)
		out := d.Bytes()
		if err != nil {
			if !bytes.Equal(out, in) {
				t.Fatalf("failed Set changed the document:\n%q\n%q", in, out)
			}
			if toks, perr := parsePointer(ptr); perr == nil && len(toks) > 0 &&
				applyPath(decoded(t, in), toks, nil, false) && !strings.Contains(err.Error(), "exceeded max depth") {
				t.Fatalf("Set %q failed on a valid path: %v\nin %q", ptr, err, in)
			}
			return
		}
		if _, perr := Parse(out); perr != nil {
			t.Fatalf("Set %q made the document unparseable: %v\nin  %q\nout %q", ptr, perr, in, out)
		}
		enc, merr := json.Marshal(v)
		if merr != nil {
			t.Fatal(merr)
		}
		toks, _ := parsePointer(ptr)
		want := decoded(t, in)
		if !applyPath(want, toks, decodeJSON(t, enc), false) {
			t.Fatalf("Set %q succeeded through a non-object\nin %q", ptr, in)
		}
		if got := decoded(t, out); !reflect.DeepEqual(got, want) {
			t.Fatalf("Set %q: wrong result\nin  %q\nout %q", ptr, in, out)
		}
		if err := d.Set(ptr, v); err != nil || !bytes.Equal(d.Bytes(), out) {
			t.Fatalf("repeating Set %q is not a no-op (%v)\nfirst  %q\nsecond %q", ptr, err, out, d.Bytes())
		}
	})
}
