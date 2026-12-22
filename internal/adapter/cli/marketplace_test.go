package cli

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func marketplaceHarness(t *testing.T) (*harness, *apptest.FakeMarketplaces) {
	t.Helper()
	fm := &apptest.FakeMarketplaces{Marketplaces: []domain.Marketplace{
		{Name: "official", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "o/official"}, Scope: domain.ScopeUser},
	}}
	h := newHarnessFor(t,
		&apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), MarketplacesPort: fm},
		&apptest.FakeAdapter{Tool: detectedTool(domain.Codex), MarketplacesPort: &apptest.FakeMarketplaces{}},
		&apptest.FakeAdapter{Tool: detectedTool(domain.OMP)}, // no marketplace port
		&apptest.FakeAdapter{Tool: domain.Tool{ID: domain.Pi, Name: "Pi"}},
	)
	return h, fm
}

func TestStripControl(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"plain", "hello world", "hello world"},
		{"keeps newline and tab", "a\nb\tc", "a\nb\tc"},
		{"osc title", "x\x1b]0;pwned\x07y", "x]0;pwnedy"},
		{"csi color", "\x1b[31mred\x1b[0m", "[31mred[0m"},
		{"c1 csi", "a\u009b2Jb", "a2Jb"},
		{"cr and del", "a\rb\x7fc", "abc"},
		{"unicode kept", "héllo ✓", "héllo ✓"},
		{"bidi embeddings and overrides", "a\u202ab\u202bc\u202cd\u202de\u202ef", "abcdef"},
		{"bidi isolates", "a\u2066b\u2067c\u2068d\u2069e", "abcde"},
		{"line and paragraph separators", "a\u2028b\u2029c", "abc"},
		{"bidi marks kept", "a\u200eb\u200fc", "a\u200eb\u200fc"},
	}
	for _, tt := range tests {
		if got := stripControl(tt.in); got != tt.want {
			t.Errorf("%s: stripControl(%q) = %q, want %q", tt.name, tt.in, got, tt.want)
		}
	}
	for _, tt := range tests {
		if got := stripControl(tt.in); strings.ContainsRune(got, 0x1b) {
			t.Errorf("%s: escape survived: %q", tt.name, got)
		}
	}
	if got := oneLine("a\x1b[2J\n b\t c"); got != "a[2J b c" {
		t.Errorf("oneLine = %q", got)
	}
}

// TestFormatError pins the error line main prints: "artio: " and the
// message, with terminal escapes, bidi controls and line separators taken
// out, since a message can quote a path or tool output.
func TestFormatError(t *testing.T) {
	err := errors.New("read /x\x1b]0;pwned\x07/\u202egnp.exe\u2028y: boom")
	if got, want := FormatError(err), "artio: read /x]0;pwned/gnp.exey: boom"; got != want {
		t.Fatalf("FormatError = %q, want %q", got, want)
	}
}

func TestMarketplaceList_AllToolsKeyedJSON(t *testing.T) {
	h, _ := marketplaceHarness(t)
	if err := h.run("-o", "json", "marketplace", "list"); err != nil {
		t.Fatal(err)
	}
	var got map[string][]apidto.Marketplace
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, h.out)
	}
	if len(got) != 2 || len(got["claude-code"]) != 1 || got["claude-code"][0].Name != "official" {
		t.Fatalf("got %+v", got)
	}
	if v, ok := got["codex"]; !ok || v == nil || len(v) != 0 {
		t.Fatalf("codex must be an empty array, got %#v (%s)", v, h.out)
	}
	if !strings.Contains(h.out.String(), `"codex": []`) {
		t.Fatalf("want [] not null:\n%s", h.out)
	}
}

func TestMarketplaceList_ToolBareArray(t *testing.T) {
	h, _ := marketplaceHarness(t)
	if err := h.run("-o", "json", "--tool", "claude-code", "marketplace", "list"); err != nil {
		t.Fatal(err)
	}
	var got []apidto.Marketplace
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || len(got) != 1 {
		t.Fatalf("%v: %s", err, h.out)
	}
}

func TestMarketplaceList_TableToolColumn(t *testing.T) {
	h, _ := marketplaceHarness(t)
	if err := h.run("marketplace", "list"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(h.out.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "TOOL") || !strings.HasPrefix(lines[1], "claude-code") {
		t.Fatalf("got %q", lines)
	}
	h2, _ := marketplaceHarness(t)
	if err := h2.run("--tool", "claude-code", "marketplace", "list"); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(h2.out.String(), "TOOL") {
		t.Fatalf("--tool must not add a TOOL column:\n%s", h2.out)
	}
}

func TestList_OtherErrorsKeepGoing(t *testing.T) {
	h, fm := marketplaceHarness(t)
	fm.Err = map[string]error{"List": domain.ErrCommandFailed}
	err := h.run("-o", "json", "marketplace", "list")
	if ExitCode(err) != 6 || !strings.HasPrefix(err.Error(), "claude-code: ") {
		t.Fatalf("err = %v (exit %d)", err, ExitCode(err))
	}
	var got map[string][]apidto.Marketplace
	if jerr := json.Unmarshal(h.out.Bytes(), &got); jerr != nil {
		t.Fatalf("%v\n%s", jerr, h.out)
	}
	if _, ok := got["codex"]; !ok || len(got) != 1 {
		t.Fatalf("the other tool must still be listed: %+v", got)
	}
	if h.err.Len() != 0 {
		t.Fatalf("the first error is returned, not also printed: %q", h.err)
	}
}

func TestList_LaterErrorsGoToStderr(t *testing.T) {
	fm1 := &apptest.FakeMarketplaces{Err: map[string]error{"List": domain.ErrCommandFailed}}
	fm2 := &apptest.FakeMarketplaces{Err: map[string]error{"List": domain.ErrConflict}}
	h := newHarnessFor(t,
		&apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), MarketplacesPort: fm1},
		&apptest.FakeAdapter{Tool: detectedTool(domain.Codex), MarketplacesPort: fm2},
	)
	err := h.run("marketplace", "list")
	if ExitCode(err) != 6 {
		t.Fatalf("exit must come from the first error: %v", err)
	}
	if strings.Count(h.err.String(), "artio: ") != 1 || !strings.Contains(h.err.String(), "artio: codex: ") {
		t.Fatalf("stderr = %q", h.err)
	}
}

func TestMarketplaceAdd_InfersType(t *testing.T) {
	cwd, _ := filepath.Abs(".")
	tests := []struct {
		name     string
		args     []string
		wantErr  string // substring; "" means success
		wantExit int
		wantType domain.SourceType
		wantVal  string
		wantRef  string
	}{
		{name: "explicit type wins", args: []string{"https://example.com/o/r", "--type", "git"}, wantType: domain.SourceGit, wantVal: "https://example.com/o/r"},
		{name: "explicit github", args: []string{"o/r", "--type", "github", "--ref", "v1"}, wantType: domain.SourceGitHub, wantVal: "o/r", wantRef: "v1"},
		{name: "bad type", args: []string{"o/r", "--type", "svn"}, wantErr: "unknown --type", wantExit: 2},
		{name: "relative local becomes absolute", args: []string{"./mkt", "--type", "local"}, wantType: domain.SourceLocal, wantVal: filepath.Join(cwd, "mkt")},
		{name: "bare relative local", args: []string{"mkt", "--type", "local"}, wantType: domain.SourceLocal, wantVal: filepath.Join(cwd, "mkt")},
		{name: "tilde local uses --home", args: []string{"~/mkt", "--type", "local", "--home", "/home/u"}, wantType: domain.SourceLocal, wantVal: "/home/u/mkt"},
		{name: "absolute local unchanged", args: []string{"/srv/mkt", "--type", "local"}, wantType: domain.SourceLocal, wantVal: "/srv/mkt"},
		{name: "inferred github", args: []string{"owner/repo"}, wantType: domain.SourceGitHub, wantVal: "owner/repo"},
		{name: "inferred git keeps --ref", args: []string{"https://github.com/o/r", "--ref", "v1"}, wantType: domain.SourceGit, wantVal: "https://github.com/o/r", wantRef: "v1"},
		{name: "inferred local becomes absolute", args: []string{"./mkt"}, wantType: domain.SourceLocal, wantVal: filepath.Join(cwd, "mkt")},
		{name: "inferred tilde uses --home", args: []string{"~/mkt", "--home", "/home/u"}, wantType: domain.SourceLocal, wantVal: "/home/u/mkt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, fm := marketplaceHarness(t)
			args := append([]string{"--tool", "claude-code", "marketplace", "add"}, tt.args...)
			err := h.run(args...)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || ExitCode(err) != tt.wantExit {
					t.Fatalf("err = %v (exit %d), want %q exit %d", err, ExitCode(err), tt.wantErr, tt.wantExit)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			added := fm.Marketplaces[len(fm.Marketplaces)-1].Source
			want := domain.MarketplaceSource{Type: tt.wantType, Value: tt.wantVal, Ref: tt.wantRef}
			if added != want {
				t.Fatalf("service got %+v, want %+v", added, want)
			}
		})
	}
}

func TestMarketplaceAdd_CannotInfer(t *testing.T) {
	h, fm := marketplaceHarness(t)
	err := h.run("--tool", "claude-code", "marketplace", "add", "plain-word")
	if ExitCode(err) != 2 || !strings.Contains(err.Error(), "cannot infer the source type of plain-word; pass --type github|git|url|local") {
		t.Fatalf("err = %v (exit %d)", err, ExitCode(err))
	}
	if len(fm.CallLog()) != 0 {
		t.Fatalf("service must not be called: %v", fm.CallLog())
	}
}

func TestMarketplaceAdd_PrintsOutputAndRestartHint(t *testing.T) {
	h, fm := marketplaceHarness(t)
	_ = fm
	if err := h.run("--tool", "claude-code", "marketplace", "add", "o/r", "--type", "github"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "Restart Claude Code to apply.") {
		t.Fatalf("out = %q", h.out)
	}
}

func TestMarketplaceAdd_JSONIsOpResultDTO(t *testing.T) {
	h, _ := marketplaceHarness(t)
	if err := h.run("-o", "json", "--tool", "claude-code", "marketplace", "add", "o/r", "--type", "github"); err != nil {
		t.Fatal(err)
	}
	var got apidto.OpResult
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || !got.RestartHint || len(got.Commands) != 1 {
		t.Fatalf("%v: %s", err, h.out)
	}
}

func TestMarketplaceRemove_ConfirmsWithCommand(t *testing.T) {
	h, fm := marketplaceHarness(t)
	h.ttyHarness("n\n")
	err := h.run("--tool", "claude-code", "marketplace", "remove", "official")
	if err == nil || err.Error() != "aborted" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.err.String(), "This will run: claude-code marketplace remove -- official") {
		t.Fatalf("prompt = %q", h.err)
	}
	if len(fm.CallLog()) != 0 {
		t.Fatalf("declined: %v", fm.CallLog())
	}

	h, fm = marketplaceHarness(t)
	h.ttyHarness("y\n")
	if err := h.run("--tool", "claude-code", "marketplace", "remove", "official"); err != nil {
		t.Fatal(err)
	}
	if got := fm.CallLog(); len(got) != 1 || got[0] != "Remove official" {
		t.Fatalf("calls = %v", got)
	}
}

func TestMarketplaceRemove_YesSkipsPrompt(t *testing.T) {
	h, fm := marketplaceHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "marketplace", "remove", "official"); err != nil {
		t.Fatal(err)
	}
	if h.err.Len() != 0 || len(fm.CallLog()) != 1 {
		t.Fatalf("stderr %q calls %v", h.err, fm.CallLog())
	}
}

func TestMarketplaceRemove_NoTTYNoYesExits2(t *testing.T) {
	h, _ := marketplaceHarness(t)
	err := h.run("--tool", "claude-code", "marketplace", "remove", "official")
	if ExitCode(err) != 2 {
		t.Fatalf("err = %v", err)
	}
}

func TestMarketplaceUpdate_Confirms(t *testing.T) {
	h, fm := marketplaceHarness(t)
	h.ttyHarness("y\n")
	if err := h.run("--tool", "claude-code", "marketplace", "update", "official"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.err.String(), "This will run: claude-code marketplace update -- official") {
		t.Fatalf("prompt = %q", h.err)
	}
	if got := fm.CallLog(); len(got) != 1 || got[0] != "Update official" {
		t.Fatalf("calls = %v", got)
	}
}

func TestMarketplaceWrites_RequireTool(t *testing.T) {
	for _, args := range [][]string{
		{"marketplace", "add", "o/r", "--type", "github"},
		{"marketplace", "remove", "x"},
		{"marketplace", "update", "x"},
		{"marketplace", "set-source", "x", "o/r"},
	} {
		h, _ := marketplaceHarness(t)
		if err := h.run(args...); ExitCode(err) != 2 {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func TestNotSupportedExit4(t *testing.T) {
	caps := allCaps("claude")
	delete(caps[domain.KindMarketplace], domain.ActRemove)
	tool := detectedTool(domain.ClaudeCode)
	tool.Capabilities = caps
	h := newHarnessFor(t, &apptest.FakeAdapter{Tool: tool, MarketplacesPort: &apptest.FakeMarketplaces{}})
	h.ttyHarness("y\n")
	err := h.run("--tool", "claude-code", "marketplace", "remove", "official")
	if ExitCode(err) != 4 {
		t.Fatalf("err = %v (exit %d)", err, ExitCode(err))
	}
	if h.err.Len() != 0 {
		t.Fatalf("must fail before prompting: %q", h.err)
	}
}

func TestNotDetectedExit3(t *testing.T) {
	h, _ := marketplaceHarness(t)
	err := h.run("--yes", "--tool", "pi", "marketplace", "remove", "x")
	if ExitCode(err) != 3 {
		t.Fatalf("err = %v", err)
	}
}

func TestMarketplaceList_StripsControlInTable(t *testing.T) {
	fm := &apptest.FakeMarketplaces{Marketplaces: []domain.Marketplace{{Name: "ev\x1b]0;x\x07il", Location: "/p\x1b[2Jq"}}}
	h := newHarnessFor(t, &apptest.FakeAdapter{Tool: detectedTool(domain.ClaudeCode), MarketplacesPort: fm})
	if err := h.run("marketplace", "list"); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(h.out.String(), 0x1b) || strings.ContainsRune(h.out.String(), 7) {
		t.Fatalf("escape reached the terminal: %q", h.out)
	}
}

// setSourceCap gives the harness's Claude Code the capability shapes the
// real adapters use: a settings edit before a command, or two commands.
func setSourceCap(h *harness, c domain.Capability) {
	marketplaceCap(h, domain.ClaudeCode, domain.ActEdit, c)
}

// marketplaceCap gives tool id capability c for action on marketplaces.
func marketplaceCap(h *harness, id domain.ToolID, action domain.Action, c domain.Capability) {
	for _, a := range h.reg.All() {
		if a.ID() == id {
			a.(*apptest.FakeAdapter).Tool.Capabilities[domain.KindMarketplace][action] = c
		}
	}
}

func TestMarketplaceSetSource_ConfirmsEveryStep(t *testing.T) {
	const claudeAdd = "claude plugin marketplace add --scope user -- <source>[#<ref>]"
	tests := []struct {
		name    string
		cap     domain.Capability
		current string // the ref the marketplace follows now
		ref     string
		target  string
		want    string
	}{
		{
			"a settings edit, then a command",
			domain.Capability{Supported: true, Via: domain.ViaCLI, Command: claudeAdd, File: "/home/u/.claude/settings.json"},
			"", "", "o/moved",
			"This will edit /home/u/.claude/settings.json, then run: claude plugin marketplace add --scope user -- o/moved.",
		},
		{
			"a settings edit, then a command, at a ref",
			domain.Capability{Supported: true, Via: domain.ViaCLI, Command: claudeAdd, File: "/home/u/.claude/settings.json"},
			"", "beta", "o/moved at beta",
			"This will edit /home/u/.claude/settings.json, then run: claude plugin marketplace add --scope user -- o/moved#beta.",
		},
		{
			"two commands",
			domain.Capability{Supported: true, Via: domain.ViaCLI, Command: "omp plugin marketplace remove <name> && omp plugin marketplace add <source>"},
			"", "", "o/moved",
			"This will run: omp plugin marketplace remove official && omp plugin marketplace add o/moved.",
		},
		{
			"leaving out --ref drops the branch it follows",
			domain.Capability{Supported: true, Via: domain.ViaCLI, Command: claudeAdd, File: "/home/u/.claude/settings.json"},
			"beta", "", "o/moved, on its default branch instead of beta",
			"then run: claude plugin marketplace add --scope user -- o/moved.",
		},
		{
			"from one branch to another",
			domain.Capability{Supported: true, Via: domain.ViaCLI, Command: claudeAdd, File: "/home/u/.claude/settings.json"},
			"beta", "v2", "o/moved at v2",
			"then run: claude plugin marketplace add --scope user -- o/moved#v2.",
		},
		{
			// Filled in one pass: a value is never read as a placeholder.
			"a ref that looks like a placeholder",
			domain.Capability{Supported: true, Via: domain.ViaCLI, Command: claudeAdd, File: "/home/u/.claude/settings.json"},
			"", "<name>", "o/moved at <name>",
			"then run: claude plugin marketplace add --scope user -- o/moved#<name>.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := []string{"--tool", "claude-code", "marketplace", "set-source", "official", "o/moved"}
			if tt.ref != "" {
				args = append(args, "--ref", tt.ref)
			}
			h, fm := marketplaceHarness(t)
			fm.Marketplaces[0].Source.Ref = tt.current
			setSourceCap(h, tt.cap)
			h.ttyHarness("n\n")
			if err := h.run(args...); err == nil || err.Error() != "aborted" {
				t.Fatalf("err = %v", err)
			}
			if !strings.Contains(h.err.String(), `Move marketplace "official" in Claude Code to `+tt.target+".") || !strings.Contains(h.err.String(), tt.want) {
				t.Fatalf("prompt = %q, want %q", h.err, tt.want)
			}
			// Reading the marketplace for the prompt is fine; changing it is not.
			if slices.ContainsFunc(fm.CallLog(), func(c string) bool { return strings.HasPrefix(c, "SetSource") }) {
				t.Fatalf("declined: %v", fm.CallLog())
			}

			h, fm = marketplaceHarness(t)
			fm.Marketplaces[0].Source.Ref = tt.current
			setSourceCap(h, tt.cap)
			h.ttyHarness("y\n")
			if err := h.run(args...); err != nil {
				t.Fatal(err)
			}
			if got := fm.Marketplaces[0].Source; got != (domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "o/moved", Ref: tt.ref}) {
				t.Fatalf("source = %+v", got)
			}
			if !strings.Contains(h.out.String(), "Restart Claude Code to apply.") {
				t.Fatalf("out = %q", h.out)
			}
		})
	}
}

// The help says what leaving out --ref does: a marketplace that follows a
// branch moves to the default branch.
func TestMarketplaceSetSource_HelpNamesTheDefaultBranch(t *testing.T) {
	h, _ := marketplaceHarness(t)
	if err := h.run("marketplace", "set-source", "--help"); err != nil {
		t.Fatal(err)
	}
	help := strings.Join(strings.Fields(h.out.String()), " ")
	if want := "Without --ref it follows the default branch."; !strings.Contains(help, want) {
		t.Errorf("help lacks %q:\n%s", want, h.out)
	}
}

func TestMarketplaceSetSource_ReadsTheSourceLikeAdd(t *testing.T) {
	h, fm := marketplaceHarness(t)
	if err := h.run("--yes", "--tool", "claude-code", "marketplace", "set-source", "official", "~/mkt", "--home", "/home/u"); err != nil {
		t.Fatal(err)
	}
	if h.err.Len() != 0 {
		t.Fatalf("stderr = %q, want no prompt with --yes", h.err)
	}
	if got := fm.Marketplaces[0].Source; got != (domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/home/u/mkt"}) {
		t.Fatalf("source = %+v", got)
	}

	h, fm = marketplaceHarness(t)
	err := h.run("--yes", "--tool", "claude-code", "marketplace", "set-source", "official", "plain-word")
	if ExitCode(err) != 2 || len(fm.CallLog()) != 0 {
		t.Fatalf("err = %v (exit %d), calls = %v; want a usage error before the service", err, ExitCode(err), fm.CallLog())
	}
}

// TestMarketplaceSource_HashPointsToRef pins the hint for Claude Code's own
// "owner/repo#beta": artio takes the branch from --ref, and says so before
// anything runs, but only to a tool whose command has a place for one.
func TestMarketplaceSource_HashPointsToRef(t *testing.T) {
	const (
		claudeAdd = "claude plugin marketplace add --scope user -- <source>[#<ref>]"
		ompAdd    = "omp plugin marketplace add <source>"
		hint      = "pass the branch, tag or commit with --ref, as in: owner/repo --ref "
	)
	for _, tc := range []struct {
		tool, cmd string
		args      []string
		want      string
	}{
		{"claude-code", claudeAdd, []string{"marketplace", "add", "owner/repo#beta"}, hint + "beta"},
		{"claude-code", claudeAdd, []string{"marketplace", "add", "--type", "github", "owner/repo#beta"}, hint + "beta"},
		{"claude-code", claudeAdd, []string{"marketplace", "set-source", "official", "owner/repo#beta"}, hint + "beta"},
		// What follows the "#" is shown only when --ref could take it.
		{"claude-code", claudeAdd, []string{"marketplace", "add", "owner/repo#a#b"}, hint + "<branch>"},
		{"claude-code", claudeAdd, []string{"marketplace", "add", "owner/repo#"}, hint + "<branch>"},
		// OMP can't follow a branch: --ref would only be refused.
		{"omp", ompAdd, []string{"marketplace", "add", "owner/repo#beta"}, "owner/repo#beta: give the repository as owner/repo"},
		{"omp", ompAdd, []string{"marketplace", "set-source", "official", "owner/repo#beta"}, "owner/repo#beta: give the repository as owner/repo"},
	} {
		t.Run(tc.tool+" "+strings.Join(tc.args, " "), func(t *testing.T) {
			h, fm := marketplaceHarness(t)
			for _, a := range []domain.Action{domain.ActAdd, domain.ActEdit} {
				marketplaceCap(h, domain.ToolID(tc.tool), a, domain.Capability{Supported: true, Via: domain.ViaCLI, Command: tc.cmd})
			}
			err := h.run(append([]string{"--yes", "--tool", tc.tool}, tc.args...)...)
			if ExitCode(err) != 2 || len(fm.CallLog()) != 0 {
				t.Fatalf("err = %v (exit %d), calls = %v; want a usage error before the service", err, ExitCode(err), fm.CallLog())
			}
			if !strings.HasSuffix(err.Error(), tc.want) {
				t.Fatalf("err = %q, want it to end %q", err, tc.want)
			}
		})
	}
}

// TestMarketplaceAdd_HashInOtherSources pins that the hint is only for a
// GitHub repository: a folder may have a "#" in its name, and a git address
// is left to the tool's own rules.
func TestMarketplaceAdd_HashInOtherSources(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		want domain.MarketplaceSource
	}{
		{"/plugins/team#2", domain.MarketplaceSource{Type: domain.SourceLocal, Value: "/plugins/team#2"}},
		{"https://git.example.com/t/p.git#main", domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/t/p.git#main"}},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			h, fm := marketplaceHarness(t)
			if err := h.run("--tool", "claude-code", "marketplace", "add", tc.arg); err != nil {
				t.Fatal(err)
			}
			if got := fm.Marketplaces[len(fm.Marketplaces)-1].Source; got != tc.want {
				t.Fatalf("source = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestWithRefGroup pins the optional ref group of a capability template, the
// same rule the web UI's commandFor follows: kept with the space before it
// (none for a suffix) when there is a ref, dropped with that space when not,
// and <ref> left for the caller to fill.
func TestWithRefGroup(t *testing.T) {
	for _, tc := range []struct {
		tmpl string
		keep bool
		want string
	}{
		{"a -- <source>[#<ref>]", true, "a -- <source>#<ref>"},
		{"a -- <source>[#<ref>]", false, "a -- <source>"},
		{"codex plugin marketplace add [--ref=<ref>] -- <source>", true, "codex plugin marketplace add --ref=<ref> -- <source>"},
		{"codex plugin marketplace add [--ref=<ref>] -- <source>", false, "codex plugin marketplace add -- <source>"},
		{"omp plugin marketplace add <source>", true, "omp plugin marketplace add <source>"},
	} {
		if got := withRefGroup(tc.tmpl, tc.keep); got != tc.want {
			t.Errorf("withRefGroup(%q, %v) = %q, want %q", tc.tmpl, tc.keep, got, tc.want)
		}
	}
}
