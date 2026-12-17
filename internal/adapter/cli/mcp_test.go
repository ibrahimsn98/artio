package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

const secret = "s3cr3t-value"

func mcpFixture() []domain.MCPServer {
	return []domain.MCPServer{
		{Name: "files", Transport: domain.TransportStdio, Command: "npx", Args: []string{"-y", "pkg"}, Env: map[string]string{"A": secret, "B": "two"}},
		{Name: "remote", Transport: domain.TransportHTTP, URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer " + secret}},
	}
}

func mcpHarness(t *testing.T) (*harness, *apptest.FakeMCP) {
	t.Helper()
	fm := &apptest.FakeMCP{Servers: mcpFixture()}
	h := newHarnessFor(t,
		&apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), MCPPort: fm},
		&apptest.FakeAdapter{Tool: detectedTool(domain.Codex), MCPPort: &apptest.FakeMCP{Servers: []domain.MCPServer{
			{Name: "cx", Transport: domain.TransportStdio, Command: "cx", Env: map[string]string{"T": secret}},
		}}},
	)
	return h, fm
}

func (h *harness) mcp(args ...string) error {
	return h.run(append([]string{"--tool", "claude-code", "mcp"}, args...)...)
}

func server(t *testing.T, fm *apptest.FakeMCP, name string) domain.MCPServer {
	t.Helper()
	for _, s := range fm.Servers {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("server %q not found in %+v", name, fm.Servers)
	return domain.MCPServer{}
}

func TestParseKV(t *testing.T) {
	t.Parallel()
	got, err := parseKV("--env", []string{"A=1", "B=x=y", "C=", "D=a,b"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "x=y", "C": "", "D": "a,b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	for _, bad := range []string{"NOEQUALS", "=v", ""} {
		_, err := parseKV("--env", []string{bad})
		if ExitCode(err) != 2 {
			t.Errorf("%q: err = %v", bad, err)
		}
		if bad != "" && strings.Contains(err.Error(), bad) {
			t.Errorf("error must not echo the value %q: %v", bad, err)
		}
	}
}

func TestMCPAdd_ParsesFlags(t *testing.T) {
	for _, argForm := range [][]string{{"--arg", "-y", "--arg", "pkg"}, {"--arg=-y", "--arg=pkg"}} {
		h, fm := mcpHarness(t)
		args := append([]string{"add", "new", "--command", "npx", "--env", "K=V"}, argForm...)
		if err := h.mcp(args...); err != nil {
			t.Fatalf("%v: %v", argForm, err)
		}
		s := server(t, fm, "new")
		if s.Transport != domain.TransportStdio || s.Command != "npx" ||
			!reflect.DeepEqual(s.Args, []string{"-y", "pkg"}) || !reflect.DeepEqual(s.Env, map[string]string{"K": "V"}) {
			t.Fatalf("%v: server = %+v", argForm, s)
		}
		if h.err.Len() != 0 {
			t.Fatalf("add must not prompt: %q", h.err)
		}
	}
}

func TestMCPAdd_CommasSurvive(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.mcp("add", "new", "--command", "c", "--arg", "a,b", "--arg", "c", "--env", "K=x,y,z"); err != nil {
		t.Fatal(err)
	}
	s := server(t, fm, "new")
	if !reflect.DeepEqual(s.Args, []string{"a,b", "c"}) || s.Env["K"] != "x,y,z" {
		t.Fatalf("server = %+v", s)
	}
}

func TestMCPAdd_URL(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.mcp("add", "r", "--url", "https://x/mcp", "--header", "Authorization=Bearer a=b"); err != nil {
		t.Fatal(err)
	}
	s := server(t, fm, "r")
	if s.Transport != domain.TransportHTTP || s.URL != "https://x/mcp" || s.Headers["Authorization"] != "Bearer a=b" || s.Command != "" {
		t.Fatalf("server = %+v", s)
	}
	h, fm = mcpHarness(t)
	if err := h.mcp("add", "r", "--url", "https://x/sse", "--transport", "sse"); err != nil {
		t.Fatal(err)
	}
	if server(t, fm, "r").Transport != domain.TransportSSE {
		t.Fatalf("server = %+v", server(t, fm, "r"))
	}
}

func TestMCPAdd_UsageErrors(t *testing.T) {
	tests := map[string][]string{
		"neither command nor url": {"add", "n"},
		"both":                    {"add", "n", "--command", "c", "--url", "https://x"},
		"transport with command":  {"add", "n", "--command", "c", "--transport", "sse"},
		"unknown transport":       {"add", "n", "--url", "https://x", "--transport", "stdio"},
		"env without equals":      {"add", "n", "--command", "c", "--env", "NOEQ"},
		"env empty key":           {"add", "n", "--command", "c", "--env", "=v"},
		"header without equals":   {"add", "n", "--url", "https://x", "--header", "NOEQ"},
		"header with command":     {"add", "n", "--command", "c", "--header", "A=b"},
		"env with url":            {"add", "n", "--url", "https://x", "--env", "A=b"},
		"arg with url":            {"add", "n", "--url", "https://x", "--arg", "a"},
		"no name":                 {"add", "--command", "c"},
	}
	for name, args := range tests {
		h, fm := mcpHarness(t)
		err := h.mcp(args...)
		if ExitCode(err) != 2 {
			t.Errorf("%s: err = %v (exit %d)", name, err, ExitCode(err))
		}
		if len(fm.CallLog()) != 0 {
			t.Errorf("%s: service called: %v", name, fm.CallLog())
		}
	}
}

func TestMCPAdd_RequiresTool(t *testing.T) {
	h, _ := mcpHarness(t)
	if err := h.run("mcp", "add", "n", "--command", "c"); ExitCode(err) != 2 {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPAdd_ExistingIsConflict(t *testing.T) {
	h, _ := mcpHarness(t)
	if err := h.mcp("add", "files", "--command", "c"); ExitCode(err) != 5 {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPAdd_NeverPrintsSecrets(t *testing.T) {
	h, _ := mcpHarness(t)
	if err := h.mcp("add", "n", "--command", "c", "--env", "K="+secret); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.out.String()+h.err.String(), secret) {
		t.Fatalf("secret printed: %q %q", h.out, h.err)
	}
}

func TestMCPList_MasksByDefault(t *testing.T) {
	h, _ := mcpHarness(t)
	if err := h.run("mcp", "list"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if strings.Contains(out, secret) || !strings.Contains(out, domain.SecretMask) {
		t.Fatalf("out = %q", out)
	}
	if !strings.HasPrefix(out, "TOOL") || !strings.Contains(out, "claude-code") || !strings.Contains(out, "codex") {
		t.Fatalf("out = %q", out)
	}

	h, _ = mcpHarness(t)
	if err := h.run("-o", "json", "mcp", "list"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.out.String(), secret) {
		t.Fatalf("json leaks: %s", h.out)
	}
	var got map[string][]apidto.McpServer
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || (*got["claude-code"][0].Env)["A"] != domain.SecretMask {
		t.Fatalf("%v: %s", err, h.out)
	}
}

func TestMCPList_ShowSecrets(t *testing.T) {
	h, _ := mcpHarness(t)
	if err := h.run("mcp", "list", "--show-secrets"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), secret) {
		t.Fatalf("out = %q", h.out)
	}
}

func TestMCPShow(t *testing.T) {
	h, _ := mcpHarness(t)
	if err := h.mcp("show", "files"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if strings.Contains(out, secret) || !strings.Contains(out, domain.SecretMask) || !strings.Contains(out, "npx") {
		t.Fatalf("out = %q", out)
	}
	h, _ = mcpHarness(t)
	if err := h.mcp("show", "files", "--show-secrets"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "A") || !strings.Contains(h.out.String(), secret) {
		t.Fatalf("out = %q", h.out)
	}
	h, _ = mcpHarness(t)
	if err := h.run("-o", "json", "--tool", "claude-code", "mcp", "show", "remote"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.out.String(), secret) {
		t.Fatalf("json leaks: %s", h.out)
	}
	if err := h.mcp("show", "nope"); ExitCode(err) != 3 {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPEdit_KeepsUnspecifiedFields(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "files", "--env", "C=3"); err != nil {
		t.Fatal(err)
	}
	got := server(t, fm, "files")
	want := domain.MCPServer{Name: "files", Transport: domain.TransportStdio, Command: "npx", Args: []string{"-y", "pkg"},
		Env: map[string]string{"A": secret, "B": "two", "C": "3"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestMCPEdit_MergeOverridesKeys(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "files", "--env", "B=new"); err != nil {
		t.Fatal(err)
	}
	if env := server(t, fm, "files").Env; !reflect.DeepEqual(env, map[string]string{"A": secret, "B": "new"}) {
		t.Fatalf("env = %v", env)
	}
	h, fm = mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "remote", "--header", "X-Id=7"); err != nil {
		t.Fatal(err)
	}
	if hd := server(t, fm, "remote").Headers; !reflect.DeepEqual(hd, map[string]string{"Authorization": "Bearer " + secret, "X-Id": "7"}) {
		t.Fatalf("headers = %v", hd)
	}
}

func TestMCPEdit_Unset(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "files", "--unset-env", "B"); err != nil {
		t.Fatal(err)
	}
	if env := server(t, fm, "files").Env; !reflect.DeepEqual(env, map[string]string{"A": secret}) {
		t.Fatalf("env = %v", env)
	}
	h, fm = mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "remote", "--unset-header", "Authorization"); err != nil {
		t.Fatal(err)
	}
	if hd := server(t, fm, "remote").Headers; len(hd) != 0 {
		t.Fatalf("headers = %v", hd)
	}
}

func TestMCPEdit_ArgReplacesList(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "files", "--arg", "-z", "--arg", "other"); err != nil {
		t.Fatal(err)
	}
	if a := server(t, fm, "files").Args; !reflect.DeepEqual(a, []string{"-z", "other"}) {
		t.Fatalf("args = %v", a)
	}
}

func TestMCPEdit_SwitchTransports(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "files", "--url", "https://x/mcp"); err != nil {
		t.Fatal(err)
	}
	got := server(t, fm, "files")
	want := domain.MCPServer{Name: "files", Transport: domain.TransportHTTP, URL: "https://x/mcp"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	h, fm = mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "remote", "--command", "run", "--arg", "a"); err != nil {
		t.Fatal(err)
	}
	got = server(t, fm, "remote")
	want = domain.MCPServer{Name: "remote", Transport: domain.TransportStdio, Command: "run", Args: []string{"a"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestMCPEdit_TransportOnURLServer(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "remote", "--transport", "sse"); err != nil {
		t.Fatal(err)
	}
	if got := server(t, fm, "remote"); got.Transport != domain.TransportSSE || got.URL != "https://example.com/mcp" {
		t.Fatalf("got %+v", got)
	}
}

func TestMCPEdit_UsageErrors(t *testing.T) {
	tests := map[string][]string{
		"nothing to change":        {"edit", "files"},
		"both command and url":     {"edit", "files", "--command", "c", "--url", "https://x"},
		"transport on stdio":       {"edit", "files", "--transport", "sse"},
		"header on stdio":          {"edit", "files", "--header", "A=b"},
		"env on url server":        {"edit", "remote", "--env", "A=b"},
		"unset-header on stdio":    {"edit", "files", "--unset-header", "A"},
		"bad kv":                   {"edit", "files", "--env", "NOEQ"},
		"empty unset":              {"edit", "files", "--unset-env", ""},
		"env after switching away": {"edit", "files", "--url", "https://x", "--env", "A=b"},
	}
	for name, args := range tests {
		h, fm := mcpHarness(t)
		err := h.run(append([]string{"--yes", "--tool", "claude-code", "mcp"}, args...)...)
		if ExitCode(err) != 2 {
			t.Errorf("%s: err = %v (exit %d)", name, err, ExitCode(err))
		}
		for _, c := range fm.CallLog() {
			if strings.HasPrefix(c, "Update") {
				t.Errorf("%s: Update called", name)
			}
		}
	}
}

func TestMCPEdit_ConfirmsAndNeverPrintsSecrets(t *testing.T) {
	h, fm := mcpHarness(t)
	h.ttyHarness("n\n")
	err := h.mcp("edit", "files", "--env", "C="+secret)
	if err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.err.String(), "This will run: claude-code mcp edit -- files") {
		t.Fatalf("prompt = %q", h.err)
	}
	if strings.Contains(h.err.String(), secret) {
		t.Fatalf("prompt leaks: %q", h.err)
	}
	for _, c := range fm.CallLog() {
		if strings.HasPrefix(c, "Update") {
			t.Fatalf("declined, calls = %v", fm.CallLog())
		}
	}
	h, fm = mcpHarness(t)
	h.ttyHarness("y\n")
	if err := h.mcp("edit", "files", "--env", "C="+secret); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.out.String()+h.err.String(), "C="+secret) {
		t.Fatalf("secret printed: %q %q", h.out, h.err)
	}
	if server(t, fm, "files").Env["C"] != secret {
		t.Fatalf("not applied")
	}
}

func TestMCPEdit_NotFoundExit3(t *testing.T) {
	h, _ := mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "nope", "--env", "A=b"); ExitCode(err) != 3 {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPRemove(t *testing.T) {
	h, fm := mcpHarness(t)
	h.ttyHarness("n\n")
	if err := h.mcp("remove", "files"); err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.err.String(), "This will run: claude-code mcp remove -- files") || len(fm.Servers) != 2 {
		t.Fatalf("prompt %q servers %v", h.err, fm.Servers)
	}
	h, fm = mcpHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "remove", "files"); err != nil || len(fm.Servers) != 1 {
		t.Fatalf("err %v servers %v", err, fm.Servers)
	}
}

func TestMCPEnableDisable(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.mcp("disable", "files"); err != nil {
		t.Fatal(err)
	}
	if err := h.mcp("enable", "files"); err != nil {
		t.Fatal(err)
	}
	if h.err.Len() != 0 {
		t.Fatalf("no prompts: %q", h.err)
	}
	got := fm.CallLog()
	if got[len(got)-2] != "SetEnabled files false" || got[len(got)-1] != "SetEnabled files true" {
		t.Fatalf("calls = %v", got)
	}
}

func TestMCP_NotSupportedExit4(t *testing.T) {
	caps := allCaps("claude")
	delete(caps[domain.KindMCP], domain.ActEdit)
	tool := detectedTool(domain.ClaudeCode)
	tool.Capabilities = caps
	h := newHarnessFor(t, &apptest.FakeAdapter{Tool: tool, MCPPort: &apptest.FakeMCP{Servers: mcpFixture()}})
	if err := h.run("--yes", "--tool", "claude-code", "mcp", "edit", "files", "--env", "A=b"); ExitCode(err) != 4 {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPList_StripsControl(t *testing.T) {
	fm := &apptest.FakeMCP{Servers: []domain.MCPServer{{Name: "e\x1b]0;x\x07vil", Transport: domain.TransportStdio, Command: "c\x1b[2J"}}}
	h := newHarnessFor(t, &apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), MCPPort: fm})
	if err := h.run("mcp", "list"); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(h.out.String(), 0x1b) || strings.ContainsRune(h.out.String(), 7) {
		t.Fatalf("out = %q", h.out)
	}
}

func TestMCPAdd_EmptyArgKept(t *testing.T) {
	h, fm := mcpHarness(t)
	if err := h.mcp("add", "new", "--command", "c", "--arg", ""); err != nil {
		t.Fatal(err)
	}
	if a := server(t, fm, "new").Args; !reflect.DeepEqual(a, []string{""}) {
		t.Fatalf("args = %q", a)
	}
}
