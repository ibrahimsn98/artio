package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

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
	if len(got.Items) != 3 || !got.Stale {
		t.Fatalf("only one tool was checked, so the report is stale: %+v", got)
	}
	h, _, _ = updateHarness(t)
	h.setClock(checkedAt)
	if err := h.run("-o", "json", "update", "check"); err != nil {
		t.Fatal(err)
	}
	got = apidto.UpdateReport{}
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || got.Stale {
		t.Fatalf("every tool was checked: %v %+v", err, got)
	}
}

func TestUpdateCheck_Summary(t *testing.T) {
	st := func(ref string, state domain.UpdateState) domain.UpdateStatus {
		return domain.UpdateStatus{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: ref, State: state}
	}
	current, newer := st("current@m", domain.StateUpToDate), st("newer@m", domain.StateAvailable)
	unknown, failed := st("unknown@m", domain.StateUnknown), st("failed@m", domain.StateError)
	const why = "; add --all to see why.\n"
	for _, tt := range []struct {
		name  string
		items []domain.UpdateStatus
		args  []string
		// last is the last line; table is whether a table comes before it.
		last  string
		table bool
	}{
		{"nothing installed", nil, nil, "Nothing to check.\n", false},
		{"all current", []domain.UpdateStatus{current}, nil, "Everything is up to date.\n", false},
		{"nothing could be checked", []domain.UpdateStatus{unknown, failed}, nil, "Couldn't check 2 of 2 items" + why, false},
		{"the only item could not be checked", []domain.UpdateStatus{failed}, nil, "Couldn't check 1 of 1 item" + why, false},
		{"some could not be checked", []domain.UpdateStatus{unknown, current, current}, nil, "No updates found. Couldn't check 1 of 3 items" + why, false},
		{"updates, some not checked", []domain.UpdateStatus{newer, failed, current}, nil, "Couldn't check 1 of 3 items" + why, true},
		{"--all lists what was not checked", []domain.UpdateStatus{current, unknown}, []string{"--all"}, "", true},
		{"--all, all current", []domain.UpdateStatus{current}, []string{"--all"}, "Everything is up to date.\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarnessFor(t, &apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), UpdatesPort: &apptest.FakeUpdates{Statuses: tt.items}})
			if err := h.run(append([]string{"update", "check"}, tt.args...)...); err != nil {
				t.Fatal(err)
			}
			out := h.out.String()
			if tt.table != strings.HasPrefix(out, "TOOL") || !strings.HasSuffix(out, tt.last) {
				t.Fatalf("out = %q", out)
			}
			if tt.table && strings.Contains(out, "No updates found") {
				t.Fatalf("out = %q", out)
			}
			if !tt.table && out != tt.last {
				t.Fatalf("out = %q, want only %q", out, tt.last)
			}
			if tt.last == "" && (strings.Contains(out, "Couldn't") || !strings.Contains(out, "unknown@m")) {
				t.Fatalf("out = %q", out)
			}
		})
	}
}

// With --tool, only that tool's items count.
func TestUpdateCheck_SummaryOfOneTool(t *testing.T) {
	h, _, _ := updateHarness(t)
	if err := h.run("update", "check"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(h.out.String(), "Couldn't check 2 of 5 items; add --all to see why.\n") {
		t.Fatalf("every tool: %q", h.out)
	}
	h.out.Reset()
	if err := h.run("update", "check", "--tool", "opencode"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(h.out.String(), "Couldn't check 1 of 2 items; add --all to see why.\n") {
		t.Fatalf("one tool: %q", h.out)
	}
}

func TestUpdateCheck_EmptyJSON(t *testing.T) {
	h := newHarnessFor(t, &apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), UpdatesPort: &apptest.FakeUpdates{}})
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

// TestUpdateCheck_JSONIsTheWholeReport pins I6: --tool narrows what is
// checked and the table, but JSON prints the whole merged report, as
// GET /updates does.
func TestUpdateCheck_JSONIsTheWholeReport(t *testing.T) {
	h, _, opencode := updateHarness(t)
	h.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.OpenCode, Kind: domain.KindSkill, Ref: "cached-oc", Current: "1", Latest: "2", State: domain.StateAvailable},
	}}
	if err := h.run("-o", "json", "update", "check", "--tool", "claude-code"); err != nil {
		t.Fatal(err)
	}
	var got apidto.UpdateReport
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, h.out)
	}
	if len(got.Items) != 4 || !strings.Contains(h.out.String(), "cached-oc") || len(opencode.CallLog()) != 0 {
		t.Fatalf("report = %s", h.out)
	}
}

// cachedReport is a report checked at checkedAt with one item of each
// state for two tools.
func cachedReport(checkedAt time.Time) domain.UpdateReport {
	return domain.UpdateReport{CheckedAt: checkedAt, Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "foo@bar", Current: "1.0", Latest: "1.1", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "same@bar", Current: "2.0", Latest: "2.0", State: domain.StateUpToDate},
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "mystery", State: domain.StateUnknown},
		{Tool: domain.OpenCode, Kind: domain.KindSkill, Ref: "oc-skill", Current: "a", Latest: "b", State: domain.StateAvailable},
		{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "broken", State: domain.StateError, Error: "boom"},
	}}
}

var checkedAt = time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC)

// TestUpdateList pins I6: "update list" prints the cached report, the CLI
// side of GET /updates. It runs no check.
func TestUpdateList(t *testing.T) {
	fresh := checkedAt.Add(time.Hour)
	stale := checkedAt.Add(7 * time.Hour) // the default window is 6h
	for _, tt := range []struct {
		name      string
		now       time.Time
		checkedAt time.Time
		args      []string
		want, not []string
	}{
		{"available only", fresh, checkedAt, nil,
			[]string{"TOOL", "foo@bar", "1.1", "oc-skill"}, []string{"same@bar", "mystery", "broken", "Last checked", "No update check"}},
		{"all", fresh, checkedAt, []string{"--all"},
			[]string{"mystery", "broken", "boom", "unknown", "error"}, []string{"same@bar"}},
		{"tool filters the table", fresh, checkedAt, []string{"--tool", "opencode"},
			[]string{"oc-skill"}, []string{"foo@bar"}},
		{"stale", stale, checkedAt, nil,
			[]string{"Last checked 2026-12-17 09:30 UTC", "artio update check", "foo@bar"}, nil},
		{"never checked", fresh, time.Time{}, nil,
			[]string{"No update check has run yet", "artio update check"}, []string{"up to date"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, claude, opencode := updateHarness(t)
			h.setClock(tt.now)
			h.cache.Report = cachedReport(tt.checkedAt)
			if tt.checkedAt.IsZero() {
				h.cache.Report.Items = nil
			}
			if err := h.run(append([]string{"update", "list"}, tt.args...)...); err != nil {
				t.Fatal(err)
			}
			out := h.out.String()
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in %q", w, out)
				}
			}
			for _, n := range tt.not {
				if strings.Contains(out, n) {
					t.Errorf("unexpected %q in %q", n, out)
				}
			}
			if len(claude.CallLog())+len(opencode.CallLog()) != 0 {
				t.Fatalf("list ran a check: %v %v", claude.CallLog(), opencode.CallLog())
			}
		})
	}
}

// A check of one tool counts for that tool's list, and for no other's.
func TestUpdateList_AfterCheckingOneTool(t *testing.T) {
	const never, partial = "No update check has run yet", "Not every tool has been checked yet"
	for _, tt := range []struct {
		name      string
		args      []string
		want, not []string
	}{
		{"that tool", []string{"--tool", "claude-code"}, []string{"foo@bar"}, []string{never, partial, "Last checked"}},
		{"another tool", []string{"--tool", "opencode"}, []string{never}, []string{"foo@bar", "up to date"}},
		{"every tool", nil, []string{partial, "artio update check", "foo@bar"}, []string{never}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, _, _ := updateHarness(t)
			h.setClock(checkedAt)
			if err := h.run("update", "check", "--tool", "claude-code"); err != nil {
				t.Fatal(err)
			}
			h.out.Reset()
			if err := h.run(append([]string{"update", "list"}, tt.args...)...); err != nil {
				t.Fatal(err)
			}
			out := h.out.String()
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in %q", w, out)
				}
			}
			for _, n := range tt.not {
				if strings.Contains(out, n) {
					t.Errorf("unexpected %q in %q", n, out)
				}
			}
		})
	}
}

// One tool checked on its own a while ago: the list says how old that is,
// and still what it found.
func TestUpdateList_OneToolStale(t *testing.T) {
	h, _, _ := updateHarness(t)
	h.setClock(checkedAt.Add(7 * time.Hour)) // the default window is 6h
	h.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "same@bar", State: domain.StateUpToDate, CheckedAt: checkedAt},
	}}
	if err := h.run("update", "list", "--tool", "claude-code"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if !strings.Contains(out, "Last checked 2026-12-17 09:30 UTC") || !strings.Contains(out, "Everything is up to date.") {
		t.Fatalf("out = %q", out)
	}
}

func TestUpdateList_JSON(t *testing.T) {
	for _, tt := range []struct {
		now   time.Time
		stale bool
	}{{checkedAt.Add(time.Hour), false}, {checkedAt.Add(7 * time.Hour), true}} {
		h, _, _ := updateHarness(t)
		h.setClock(tt.now)
		h.cache.Report = cachedReport(checkedAt)
		if err := h.run("-o", "json", "update", "list", "--tool", "opencode"); err != nil {
			t.Fatal(err)
		}
		var got apidto.UpdateReport
		if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
			t.Fatalf("%v\n%s", err, h.out)
		}
		if len(got.Items) != 5 || got.Stale != tt.stale || got.CheckedAt == nil || !got.CheckedAt.Equal(checkedAt) {
			t.Fatalf("stale=%v: report = %s", tt.stale, h.out)
		}
	}
}
