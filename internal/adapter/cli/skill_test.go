package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func skillDetail(name, path string) domain.SkillDetail {
	return domain.SkillDetail{
		Skill: domain.Skill{Name: name, Description: "Does " + name, Path: path, Origin: domain.OriginUser, Scope: domain.ScopeUser},
		Body:  "# " + name + "\nbody text\n",
	}
}

func skillHarness(t *testing.T, caps domain.Capabilities, skills ...domain.SkillDetail) (*harness, *apptest.FakeSkills) {
	t.Helper()
	fs := &apptest.FakeSkills{Skills: skills}
	tool := detectedTool(domain.ClaudeCode)
	if caps != nil {
		tool.Capabilities = caps
	}
	h := newHarnessFor(t,
		&apptest.FakeAdapter{Tool: tool, SkillsPort: fs},
		&apptest.FakeAdapter{Tool: detectedTool(domain.Codex), SkillsPort: &apptest.FakeSkills{Skills: []domain.SkillDetail{skillDetail("cx", "/c/cx")}}},
	)
	return h, fs
}

func TestSkillList_AllTools(t *testing.T) {
	h, _ := skillHarness(t, nil, skillDetail("alpha", "/s/alpha"))
	if err := h.run("skill", "list"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(h.out.String(), "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "TOOL") || !strings.HasPrefix(lines[1], "claude-code") || !strings.Contains(lines[1], "alpha") {
		t.Fatalf("got %q", lines)
	}
	h, _ = skillHarness(t, nil, skillDetail("alpha", "/s/alpha"))
	if err := h.run("-o", "json", "skill", "list"); err != nil {
		t.Fatal(err)
	}
	var got map[string][]apidto.Skill
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || got["codex"][0].Name != "cx" {
		t.Fatalf("%v: %s", err, h.out)
	}
}

func TestSkillShow_MetadataThenBody(t *testing.T) {
	d := skillDetail("alpha", "/s/alpha")
	d.Description = "evil\x1b]0;pwn\x07 desc"
	d.Body = "# H\x1b[2J\nline\ttab\n"
	h, _ := skillHarness(t, nil, d)
	if err := h.run("--tool", "claude-code", "skill", "show", "alpha"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if strings.ContainsRune(out, 0x1b) || strings.ContainsRune(out, 7) {
		t.Fatalf("escape reached the terminal: %q", out)
	}
	meta := strings.Index(out, "alpha")
	body := strings.Index(out, "# H[2J")
	if meta < 0 || body < 0 || meta > body || !strings.Contains(out, "/s/alpha") || !strings.Contains(out, "line\ttab") {
		t.Fatalf("out = %q", out)
	}
}

func TestSkillShow_JSONIsDTO(t *testing.T) {
	h, _ := skillHarness(t, nil, skillDetail("alpha", "/s/alpha"))
	if err := h.run("-o", "json", "--tool", "claude-code", "skill", "show", "alpha"); err != nil {
		t.Fatal(err)
	}
	var got apidto.SkillDetail
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || got.Body == "" || got.Path != "/s/alpha" {
		t.Fatalf("%v: %s", err, h.out)
	}
}

func TestSkillShow_RequiresToolAndNotFound(t *testing.T) {
	h, _ := skillHarness(t, nil, skillDetail("alpha", "/s/alpha"))
	if err := h.run("skill", "show", "alpha"); ExitCode(err) != 2 {
		t.Fatalf("err = %v", err)
	}
	if err := h.run("--tool", "claude-code", "skill", "show", "nope"); ExitCode(err) != 3 {
		t.Fatalf("err = %v", err)
	}
	if err := h.run("--tool", "claude-code", "skill", "show", "../etc"); ExitCode(err) != 2 {
		t.Fatalf("err = %v", err)
	}
}

func TestSkillDelete_PromptShowsPath(t *testing.T) {
	h, fs := skillHarness(t, nil, skillDetail("alpha", "/home/u/.claude/skills/alpha"))
	h.ttyHarness("n\n")
	err := h.run("--tool", "claude-code", "skill", "delete", "alpha")
	if err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.err.String(), "/home/u/.claude/skills/alpha") {
		t.Fatalf("prompt = %q", h.err)
	}
	for _, c := range fs.CallLog() {
		if strings.HasPrefix(c, "Delete") {
			t.Fatalf("declined, calls = %v", fs.CallLog())
		}
	}
}

func TestSkillDelete_Yes(t *testing.T) {
	h, fs := skillHarness(t, nil, skillDetail("alpha", "/s/alpha"))
	if err := h.run("--yes", "--tool", "claude-code", "skill", "delete", "alpha"); err != nil {
		t.Fatal(err)
	}
	if len(fs.Skills) != 0 || !strings.Contains(h.out.String(), "Restart Claude Code to apply.") {
		t.Fatalf("skills = %v out = %q", fs.Skills, h.out)
	}
}

func TestSkillDelete_ReadOnlyExit4BeforePrompt(t *testing.T) {
	d := skillDetail("alpha", "/s/alpha")
	d.ReadOnly = true
	h, _ := skillHarness(t, nil, d)
	h.ttyHarness("y\n")
	err := h.run("--tool", "claude-code", "skill", "delete", "alpha")
	if ExitCode(err) != 4 || h.err.Len() != 0 {
		t.Fatalf("err = %v, stderr = %q", err, h.err)
	}
}

func TestSkillDelete_NotFound(t *testing.T) {
	h, _ := skillHarness(t, nil)
	if err := h.run("--yes", "--tool", "claude-code", "skill", "delete", "nope"); ExitCode(err) != 3 {
		t.Fatalf("err = %v", err)
	}
}

func TestSkillUpdate_One(t *testing.T) {
	h, fs := skillHarness(t, nil, skillDetail("alpha", "/s/alpha"))
	h.ttyHarness("y\n")
	if err := h.run("--tool", "claude-code", "skill", "update", "alpha"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.err.String(), "claude-code skill update -- alpha") {
		t.Fatalf("prompt = %q", h.err)
	}
	if got := fs.CallLog(); got[len(got)-1] != "Update alpha" {
		t.Fatalf("calls = %v", got)
	}
}

func TestSkillUpdateAll(t *testing.T) {
	h, fs := skillHarness(t, nil, skillDetail("alpha", "/s/alpha"), skillDetail("beta", "/s/beta"))
	h.cache.Report.Items = []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "alpha", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "beta", State: domain.StateUpToDate},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "p@m", State: domain.StateAvailable},
	}
	if err := h.run("--yes", "--tool", "claude-code", "skill", "update", "--all"); err != nil {
		t.Fatal(err)
	}
	if got := fs.CallLog(); len(got) != 1 || got[0] != "Update alpha" {
		t.Fatalf("calls = %v", got)
	}
}

func TestSkillUpdate_NotSupportedExit4(t *testing.T) {
	caps := allCaps("claude")
	delete(caps[domain.KindSkill], domain.ActUpdate)
	h, _ := skillHarness(t, caps, skillDetail("alpha", "/s/alpha"))
	h.ttyHarness("y\n")
	if err := h.run("--tool", "claude-code", "skill", "update", "alpha"); ExitCode(err) != 4 || h.err.Len() != 0 {
		t.Fatalf("err = %v, stderr %q", err, h.err)
	}
}

// A shared-installer skill lives once in ~/.agents/skills and is linked
// into each tool, so updating it changes it everywhere: the prompt says so.
func TestSkillUpdate_SharedWarnsEveryTool(t *testing.T) {
	shared := skillDetail("alpha", "/s/alpha")
	shared.Origin = domain.OriginShared
	h, fs := skillHarness(t, nil, shared, skillDetail("beta", "/s/beta"))
	h.ttyHarness("n\n")
	if err := h.run("--tool", "claude-code", "skill", "update", "alpha"); err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.err.String(), sharedSkillWarning) {
		t.Fatalf("prompt = %q, want the shared-skill warning", h.err)
	}
	for _, c := range fs.CallLog() {
		if strings.HasPrefix(c, "Update") {
			t.Fatalf("declined, calls = %v", fs.CallLog())
		}
	}

	h.err.Reset()
	h.ttyHarness("n\n")
	_ = h.run("--tool", "claude-code", "skill", "update", "beta")
	if strings.Contains(h.err.String(), sharedSkillWarning) || !strings.Contains(h.err.String(), "beta") {
		t.Fatalf("own skill prompt = %q, want no shared-skill warning", h.err)
	}
}

// --all updates only shared skills (the report checks no other kind), so
// its prompt carries the warning too.
func TestSkillUpdateAll_WarnsEveryTool(t *testing.T) {
	h, _ := skillHarness(t, nil, skillDetail("alpha", "/s/alpha"))
	h.cache.Report.Items = []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "alpha", State: domain.StateAvailable},
	}
	h.ttyHarness("n\n")
	if err := h.run("--tool", "claude-code", "skill", "update", "--all"); err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.err.String(), sharedSkillsWarning) {
		t.Fatalf("prompt = %q, want the shared-skills warning", h.err)
	}
	if sharedSkillWarning != "Shared skill: updating it affects every tool that links it." ||
		sharedSkillsWarning != "Shared skills: updating them affects every tool that links them." {
		t.Fatalf("warnings = %q, %q", sharedSkillWarning, sharedSkillsWarning)
	}
}
