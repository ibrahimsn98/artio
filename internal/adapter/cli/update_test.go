package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func updateHarness(t *testing.T) (*harness, *apptest.FakeUpdates, *apptest.FakeUpdates) {
	t.Helper()
	claude := &apptest.FakeUpdates{Statuses: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "foo@bar", Current: "1.0", Latest: "1.1", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "same@bar", Current: "2.0", Latest: "2.0", State: domain.StateUpToDate},
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "mystery", State: domain.StateUnknown},
	}}
	opencode := &apptest.FakeUpdates{Statuses: []domain.UpdateStatus{
		{Tool: domain.OpenCode, Kind: domain.KindSkill, Ref: "oc-skill", Current: "a", Latest: "b", State: domain.StateAvailable},
		{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "broken", State: domain.StateError, Error: "boom\x1b]0;x\x07 failed"},
	}}
	h := newHarnessFor(t,
		&apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), UpdatesPort: claude},
		&apptest.FakeAdapter{Tool: detectedTool(domain.OpenCode), UpdatesPort: opencode},
		&apptest.FakeAdapter{Tool: domain.Tool{ID: domain.Pi, Name: "Pi"}, UpdatesPort: &apptest.FakeUpdates{}},
	)
	return h, claude, opencode
}

func TestUpdateCheck_PrintsAvailable(t *testing.T) {
	h, _, _ := updateHarness(t)
	if err := h.run("update", "check"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{"foo@bar", "1.0", "1.1", "oc-skill", "claude-code", "opencode"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	for _, not := range []string{"same@bar", "mystery", "broken", "boom"} {
		if strings.Contains(out, not) {
			t.Errorf("unexpected %q in %q", not, out)
		}
	}
	if !strings.HasPrefix(out, "TOOL") {
		t.Errorf("header = %q", out)
	}
}

func TestUpdateCheck_AllIncludesUnknownAndError(t *testing.T) {
	h, _, _ := updateHarness(t)
	if err := h.run("update", "check", "--all"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{"mystery", "broken", "boom", "unknown", "error", "foo@bar"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if strings.Contains(out, "same@bar") {
		t.Errorf("up-to-date items stay hidden: %q", out)
	}
	if strings.ContainsRune(out, 0x1b) || strings.ContainsRune(out, 7) {
		t.Errorf("escape in output: %q", out)
	}
}

func TestUpdateCheck_ToolFilter(t *testing.T) {
	h, claude, opencode := updateHarness(t)
	if err := h.run("update", "check", "--tool", "opencode"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if !strings.Contains(out, "oc-skill") || strings.Contains(out, "foo@bar") {
		t.Fatalf("out = %q", out)
	}
	if len(claude.CallLog()) != 0 || len(opencode.CallLog()) != 1 {
		t.Fatalf("only opencode is checked: %v %v", claude.CallLog(), opencode.CallLog())
	}
}

func TestUpdateCheck_JSONReport(t *testing.T) {
	h, _, _ := updateHarness(t)
	if err := h.run("-o", "json", "update", "check", "--tool", "claude-code"); err != nil {
		t.Fatal(err)
	}
	var got apidto.UpdateReport
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, h.out)
	}
	if len(got.Items) != 3 || got.Stale {
		t.Fatalf("report = %+v", got)
	}
}

func TestUpdateCheck_NothingAvailable(t *testing.T) {
	h := newHarnessFor(t, &apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), UpdatesPort: &apptest.FakeUpdates{}})
	if err := h.run("update", "check"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "up to date") {
		t.Fatalf("out = %q", h.out)
	}
	h = newHarnessFor(t, &apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), UpdatesPort: &apptest.FakeUpdates{}})
	if err := h.run("-o", "json", "update", "check"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), `"items": []`) {
		t.Fatalf("items must be [] not null: %s", h.out)
	}
}

func TestUpdateCheck_NotDetectedExit3(t *testing.T) {
	h, _, _ := updateHarness(t)
	if err := h.run("update", "check", "--tool", "pi"); ExitCode(err) != 3 {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateCheck_RejectsArgs(t *testing.T) {
	h, _, _ := updateHarness(t)
	if err := h.run("update", "check", "extra"); ExitCode(err) != 2 {
		t.Fatalf("err = %v", err)
	}
	if err := h.run("update"); err != nil {
		t.Fatalf("bare group prints help: %v", err)
	}
}
