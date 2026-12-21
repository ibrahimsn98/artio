package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func pluginHarness(t *testing.T) (*harness, *apptest.FakePlugins, *apptest.FakePlugins) {
	t.Helper()
	on := true
	claude := &apptest.FakePlugins{
		Plugins: []domain.Plugin{{ID: "foo@bar", Name: "foo", Marketplace: "bar", Version: "1.0", Enabled: &on, Scope: domain.ScopeUser}},
		CatalogEntries: []domain.CatalogEntry{
			{Name: "foo", Marketplace: "bar", Description: "Does \x1b]0;pwn\x07things", Installed: true},
			{Name: "baz", Marketplace: "bar"},
		},
	}
	codex := &apptest.FakePlugins{Plugins: []domain.Plugin{{ID: "c@m", Name: "c", Marketplace: "m"}}}
	h := newHarnessFor(t,
		&apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), PluginsPort: claude},
		&apptest.FakeAdapter{Tool: detectedTool(domain.Codex), PluginsPort: codex},
		&apptest.FakeAdapter{Tool: detectedTool(domain.OMP)},
		&apptest.FakeAdapter{Tool: domain.Tool{ID: domain.Pi, Name: "Pi"}, PluginsPort: &apptest.FakePlugins{}},
	)
	return h, claude, codex
}

func TestPluginInstall_RequiresTool(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	err := h.run("plugin", "install", "foo@bar")
	if ExitCode(err) != 2 {
		t.Fatalf("err = %v (exit %d), want exit 2", err, ExitCode(err))
	}
	if len(claude.CallLog()) != 0 {
		t.Fatalf("calls = %v", claude.CallLog())
	}
}

func TestPluginList_AllToolsHasToolColumn(t *testing.T) {
	h, _, _ := pluginHarness(t)
	if err := h.run("plugin", "list"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(h.out.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want header + 2 rows (undetected and unsupported tools skipped), got %q", lines)
	}
	if f := strings.Fields(lines[0]); f[0] != "TOOL" || f[1] != "ID" {
		t.Errorf("header = %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "claude-code") || !strings.Contains(lines[1], "foo@bar") {
		t.Errorf("row 1 = %q", lines[1])
	}
	if !strings.HasPrefix(lines[2], "codex") {
		t.Errorf("row 2 = %q", lines[2])
	}
}

func TestPluginList_JSON(t *testing.T) {
	h, _, _ := pluginHarness(t)
	if err := h.run("-o", "json", "plugin", "list"); err != nil {
		t.Fatal(err)
	}
	var got map[string][]apidto.Plugin
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["claude-code"][0].ID != "foo@bar" {
		t.Fatalf("got %+v", got)
	}
}

func TestPluginListAvailable_CatalogPerTool(t *testing.T) {
	h, claude, codex := pluginHarness(t)
	if err := h.run("plugin", "list", "--available"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if strings.ContainsRune(out, 0x1b) || strings.ContainsRune(out, 7) {
		t.Fatalf("escape in output: %q", out)
	}
	if !strings.Contains(out, "baz") || !strings.Contains(out, "TOOL") {
		t.Fatalf("out = %q", out)
	}
	if got := claude.CallLog(); len(got) != 1 || got[0] != "Catalog" {
		t.Errorf("claude calls = %v", got)
	}
	if got := codex.CallLog(); len(got) != 1 || got[0] != "Catalog" {
		t.Errorf("codex calls = %v", got)
	}
}

func TestPluginListAvailable_JSONKeyed(t *testing.T) {
	h, _, _ := pluginHarness(t)
	if err := h.run("-o", "json", "plugin", "list", "--available"); err != nil {
		t.Fatal(err)
	}
	var got map[string][]apidto.CatalogEntry
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got["claude-code"]) != 2 || got["codex"] == nil || len(got["codex"]) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestPluginInstall_NoPromptAndHint(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	if err := h.run("--tool", "claude-code", "plugin", "install", "new@bar"); err != nil {
		t.Fatal(err)
	}
	if h.err.Len() != 0 {
		t.Fatalf("install must not prompt: %q", h.err)
	}
	if got := claude.CallLog(); len(got) != 1 || got[0] != "Install new@bar" {
		t.Fatalf("calls = %v", got)
	}
	if !strings.Contains(h.out.String(), "Restart Claude Code to apply.") {
		t.Fatalf("out = %q", h.out)
	}
}

func TestPluginUninstall_PromptShowsCommand(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	h.ttyHarness("n\n")
	if err := h.run("--tool", "claude-code", "plugin", "uninstall", "foo@bar"); err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.err.String(), "This will run: claude-code plugin remove -- foo@bar") {
		t.Fatalf("prompt = %q", h.err)
	}
	if len(claude.CallLog()) != 0 {
		t.Fatalf("declined, calls = %v", claude.CallLog())
	}
}

func TestPluginUninstall_Yes(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "plugin", "uninstall", "foo@bar"); err != nil {
		t.Fatal(err)
	}
	if got := claude.CallLog(); len(got) != 1 || got[0] != "Uninstall foo@bar" {
		t.Fatalf("calls = %v", got)
	}
}

func TestPluginEnableDisable(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	if err := h.run("--tool", "claude-code", "plugin", "disable", "foo@bar"); err != nil {
		t.Fatal(err)
	}
	if err := h.run("--tool", "claude-code", "plugin", "enable", "foo@bar"); err != nil {
		t.Fatal(err)
	}
	if h.err.Len() != 0 {
		t.Fatalf("no prompts: %q", h.err)
	}
	got := claude.CallLog()
	if len(got) != 2 || got[0] != "SetEnabled foo@bar false" || got[1] != "SetEnabled foo@bar true" {
		t.Fatalf("calls = %v", got)
	}
}

func TestPluginUpdate_One(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	h.ttyHarness("y\n")
	if err := h.run("--tool", "claude-code", "plugin", "update", "foo@bar"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.err.String(), "claude-code plugin update -- foo@bar") {
		t.Fatalf("prompt = %q", h.err)
	}
	if got := claude.CallLog(); len(got) != 1 || got[0] != "Update foo@bar" {
		t.Fatalf("calls = %v", got)
	}
}

func TestPluginUpdate_ArgsXorAll(t *testing.T) {
	for _, args := range [][]string{
		{"--tool", "claude-code", "plugin", "update"},
		{"--tool", "claude-code", "plugin", "update", "foo@bar", "--all"},
		{"plugin", "update", "--all"},
	} {
		h, _, _ := pluginHarness(t)
		if err := h.run(args...); ExitCode(err) != 2 {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func availablePlugin(h *harness, refs ...string) {
	for _, r := range refs {
		h.cache.Report.Items = append(h.cache.Report.Items, domain.UpdateStatus{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: r, State: domain.StateAvailable})
	}
}

func TestPluginUpdateAll(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	claude.Plugins = append(claude.Plugins, domain.Plugin{ID: "two@bar", Name: "two"})
	availablePlugin(h, "foo@bar", "two@bar")
	h.ttyHarness("y\n")
	if err := h.run("--tool", "claude-code", "plugin", "update", "--all"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.err.String(), "foo@bar, two@bar") {
		t.Fatalf("prompt must list the plugins: %q", h.err)
	}
	if got := claude.CallLog(); len(got) != 2 {
		t.Fatalf("calls = %v", got)
	}
	if strings.Count(h.out.String(), "Restart Claude Code to apply.") != 1 {
		t.Fatalf("one hint expected: %q", h.out)
	}
}

func TestPluginUpdateAll_Declined(t *testing.T) {
	h, claude, _ := pluginHarness(t)
	availablePlugin(h, "foo@bar")
	h.ttyHarness("n\n")
	if err := h.run("--tool", "claude-code", "plugin", "update", "--all"); err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if len(claude.CallLog()) != 0 {
		t.Fatalf("calls = %v", claude.CallLog())
	}
}

func TestPluginUpdateAll_JSONArrayNeverNull(t *testing.T) {
	h, _, _ := pluginHarness(t)
	if err := h.run("-o", "json", "--tool", "claude-code", "plugin", "update", "--all"); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "[]\n" {
		t.Fatalf("out = %q", h.out)
	}

	h, _, _ = pluginHarness(t)
	availablePlugin(h, "foo@bar")
	if err := h.run("-o", "json", "--yes", "--tool", "claude-code", "plugin", "update", "--all"); err != nil {
		t.Fatal(err)
	}
	var got []apidto.OpResult
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || len(got) != 1 {
		t.Fatalf("%v: %s", err, h.out)
	}
}

func TestPlugin_OutputControlStripped(t *testing.T) {
	h, _, _ := pluginHarness(t)
	res := domain.OpResult{Output: "done\x1b]0;pwn\x07\x1b[2J ok", RestartHint: true}
	if err := printResult(newTestCmd(h, "table"), h.d, domain.ClaudeCode, res); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(h.out.String(), 0x1b) || strings.ContainsRune(h.out.String(), 7) {
		t.Fatalf("out = %q", h.out)
	}
	if !strings.Contains(h.out.String(), "done]0;pwn[2J ok") {
		t.Fatalf("visible text must survive: %q", h.out)
	}
}

func TestPrintResult_Notes(t *testing.T) {
	h, _, _ := pluginHarness(t)
	res := domain.OpResult{Output: "added", Notes: []string{"Auto-update is off\x1b[2J now."}, RestartHint: true}
	if err := printResult(newTestCmd(h, "table"), h.d, domain.ClaudeCode, res); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	note := strings.Index(out, "Auto-update is off[2J now.\n")
	if strings.ContainsRune(out, 0x1b) || note < strings.Index(out, "added") || note > strings.Index(out, "Restart") {
		t.Fatalf("out = %q, want the note on its own line between the output and the restart line, without escapes", out)
	}
}
