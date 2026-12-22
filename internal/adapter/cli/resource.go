package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// stripControl removes C0 and C1 control characters (and DEL) except newline
// and tab, the bidirectional embedding, override and isolate controls
// (U+202A-U+202E, U+2066-U+2069), and the line and paragraph separators
// (U+2028, U+2029). Third-party text (skill bodies, descriptions, command
// output, paths in error messages) can carry ANSI or OSC escapes that would
// otherwise rewrite the terminal, bidi controls that make text read
// differently from what it is ("Trojan Source"), or separators that some
// terminals and viewers break lines at. Table output and error lines pass
// such text through here. JSON output is left alone: encoding escapes
// control characters already.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20, r >= 0x7f && r <= 0x9f,
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069,
			r == 0x2028, r == 0x2029:
			return -1
		}
		return r
	}, s)
}

// FormatError renders err as the line artio prints for it on stderr,
// "artio: <message>", sanitised by stripControl: a message can quote a
// path, a tool's output or other text artio does not control.
func FormatError(err error) string {
	return "artio: " + stripControl(err.Error())
}

// oneLine is stripControl for table cells: it also collapses all whitespace
// so that a multi-line description cannot break the table.
func oneLine(s string) string {
	return strings.Join(strings.Fields(stripControl(s)), " ")
}

func dateCell(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04")
}

// enabledCell shows a tri-state enabled flag: "-" when the tool has none.
func enabledCell(b *bool) string {
	if b == nil {
		return ""
	}
	return yesNo(*b)
}

// listSpec describes one resource's list command: how to fetch it for a
// tool, how to map it to its DTO, and its table columns.
type listSpec[T, D any] struct {
	fetch func(ctx context.Context, id domain.ToolID) ([]T, error)
	dto   func(T) D
	cols  []string
	cells func(T) []string
}

// listResource implements "<resource> list". With --tool it prints that
// tool's items (JSON: the bare array). Without it, it walks every detected
// tool in registry order (JSON: an object keyed by tool id, table: a leading
// TOOL column), skipping tools that lack the resource. Other per-tool errors
// do not stop the walk: all but the first are printed to stderr as they
// happen, and the first is returned so that the exit code comes from it and
// main prints it once.
func listResource[T, D any](cmd *cobra.Command, d Deps, s listSpec[T, D]) error {
	ctx := cmd.Context()
	format := outputFlag(cmd)
	id, set, err := toolFlag(cmd)
	if err != nil {
		return err
	}
	if set {
		items, err := s.fetch(ctx, id)
		if err != nil {
			return err
		}
		return render(d, format, apidto.List(items, s.dto), func(w *tabwriter.Writer) {
			header(w, s.cols...)
			for _, it := range items {
				row(w, s.cells(it)...)
			}
		})
	}

	tools, err := d.App.Tools.List(ctx)
	if err != nil {
		return err
	}
	type group struct {
		id    domain.ToolID
		items []T
	}
	var groups []group
	var first error
	for _, t := range tools {
		if !t.Detected {
			continue
		}
		items, err := s.fetch(ctx, t.ID)
		switch {
		case err == nil:
			groups = append(groups, group{t.ID, items})
		case errors.Is(err, domain.ErrNotSupported), errors.Is(err, domain.ErrToolNotDetected):
		default:
			err = fmt.Errorf("%s: %w", t.ID, err)
			if first == nil {
				first = err
			} else {
				_, _ = fmt.Fprintln(d.Err, FormatError(err))
			}
		}
	}

	keyed := make(map[string][]D, len(groups))
	for _, g := range groups {
		keyed[string(g.id)] = apidto.List(g.items, s.dto)
	}
	if err := render(d, format, keyed, func(w *tabwriter.Writer) {
		header(w, append([]string{"tool"}, s.cols...)...)
		for _, g := range groups {
			for _, it := range g.items {
				row(w, append([]string{string(g.id)}, s.cells(it)...)...)
			}
		}
	}); err != nil {
		return err
	}
	return first
}

// restartLine is the hint printed after a successful change.
func restartLine(id domain.ToolID) string {
	return fmt.Sprintf("Restart %s to apply.", id.DisplayName())
}

// printResult reports a successful mutation: JSON prints the OpResult DTO;
// the table prints the tool's output, then the restart hint when the result
// asks for one.
func printResult(cmd *cobra.Command, d Deps, id domain.ToolID, res domain.OpResult) error {
	return printResults(cmd, d, id, false, []domain.OpResult{res})
}

// printResults is printResult for commands that may change several items.
// JSON prints one DTO, or an array of them when many is set (never null).
func printResults(cmd *cobra.Command, d Deps, id domain.ToolID, many bool, results []domain.OpResult) error {
	format := outputFlag(cmd)
	if err := checkFormat(format); err != nil {
		return err
	}
	if format == formatJSON {
		if many {
			return render(d, format, apidto.List(results, apidto.OpResultToDTO), nil)
		}
		return render(d, format, apidto.OpResultToDTO(results[0]), nil)
	}
	hint := false
	for _, r := range results {
		if out := stripControl(r.Output); out != "" {
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			if _, err := fmt.Fprint(d.Out, out); err != nil {
				return err
			}
		}
		for _, n := range r.Notes {
			if _, err := fmt.Fprintln(d.Out, stripControl(n)); err != nil {
				return err
			}
		}
		hint = hint || r.RestartHint
	}
	if hint {
		_, err := fmt.Fprintln(d.Out, restartLine(id))
		return err
	}
	return nil
}

// authorize returns the tool and the capability for an action, failing with
// ErrToolNotDetected or ErrNotSupported before anything is asked or run.
func authorize(ctx context.Context, d Deps, id domain.ToolID, kind domain.ResourceKind, action domain.Action) (domain.Tool, domain.Capability, error) {
	tool, err := d.App.Tools.Get(ctx, id)
	if err != nil {
		return domain.Tool{}, domain.Capability{}, err
	}
	if !tool.Detected {
		return domain.Tool{}, domain.Capability{}, fmt.Errorf("tool %q: %w", id, domain.ErrToolNotDetected)
	}
	c := tool.Capabilities.Get(kind, action)
	if !c.Supported {
		return domain.Tool{}, domain.Capability{}, fmt.Errorf("tool %q: %s %s: %w", id, kind, action, domain.ErrNotSupported)
	}
	return tool, c, nil
}

// fillPlaceholders substitutes the argument into a capability's display
// template ("claude plugin uninstall -- <id>").
func fillPlaceholders(tmpl, arg string) string {
	mkt := arg
	if i := strings.LastIndex(arg, "@"); i >= 0 {
		mkt = arg[i+1:]
	}
	return strings.NewReplacer("<id>", arg, "<name>", arg, "<source>", arg, "<marketplace>", mkt).Replace(tmpl)
}

// refGroup matches a template's optional ref group, "[...<ref>...]", with the
// whitespace before it: " [--ref=<ref>]" in Codex's add, "[#<ref>]" (none) in
// Claude Code's.
var refGroup = regexp.MustCompile(`(\s*)\[([^\[\]]*<ref>[^\[\]]*)\]`)

// withRefGroup keeps a template's optional ref group, without its brackets
// and with the whitespace before it, or drops it with that whitespace. It
// fills nothing: the caller fills <ref> with the other placeholders, in one
// pass, so no value is read as a placeholder. The web UI's commandFor follows
// the same rule.
func withRefGroup(tmpl string, keep bool) string {
	return refGroup.ReplaceAllStringFunc(tmpl, func(m string) string {
		if !keep {
			return ""
		}
		g := refGroup.FindStringSubmatch(m)
		return g[1] + g[2]
	})
}

// confirmAction asks before a destructive action. The prompt names what will
// happen: the capability's command (with arg filled in) for a tool CLI, or
// the file it edits. file, when set, is the path the action touches and is
// always shown (skill delete passes the skill's real path).
func confirmAction(cmd *cobra.Command, d Deps, id domain.ToolID, c domain.Capability, verb string, kind domain.ResourceKind, arg, file string) error {
	return confirmActionNote(cmd, d, id, c, verb, kind, arg, file, "")
}

// confirmActionNote is confirmAction with a warning sentence, when not "",
// before the question.
func confirmActionNote(cmd *cobra.Command, d Deps, id domain.ToolID, c domain.Capability, verb string, kind domain.ResourceKind, arg, file, note string) error {
	var effect string
	switch {
	case c.Via == domain.ViaCLI && c.Command != "":
		effect = "This will run: " + fillPlaceholders(c.Command, arg) + "."
	case file == "" && c.Command != "":
		effect = "This will change: " + fillPlaceholders(c.Command, arg) + "."
	}
	if file != "" {
		effect = strings.TrimSpace(effect + " Path: " + file + ".")
	}
	effect = strings.TrimSpace(effect + " " + note)
	if effect != "" {
		effect = " " + oneLine(effect)
	}
	prompt := fmt.Sprintf("%s %s %q in %s.%s Continue?", verb, kind, arg, id.DisplayName(), effect)
	return confirmOrAbort(cmd.Context(), d, yesFlag(cmd), prompt)
}

// destructive is the common path of remove, uninstall and update commands:
// check the capability, confirm, run fn, print the result.
func destructive(cmd *cobra.Command, d Deps, kind domain.ResourceKind, action domain.Action, verb, arg string, run func(context.Context, domain.ToolID) (domain.OpResult, error)) error {
	id, err := requireTool(cmd)
	if err != nil {
		return err
	}
	_, c, err := authorize(cmd.Context(), d, id, kind, action)
	if err != nil {
		return err
	}
	if err := confirmAction(cmd, d, id, c, verb, kind, arg, ""); err != nil {
		return err
	}
	res, err := run(cmd.Context(), id)
	if err != nil {
		return err
	}
	return printResult(cmd, d, id, res)
}

// simple is the common path of non-destructive writes (add, install, enable,
// disable): no prompt.
func simple(cmd *cobra.Command, d Deps, run func(context.Context, domain.ToolID) (domain.OpResult, error)) error {
	id, err := requireTool(cmd)
	if err != nil {
		return err
	}
	res, err := run(cmd.Context(), id)
	if err != nil {
		return err
	}
	return printResult(cmd, d, id, res)
}

// updateAll updates every item the cached update report marks available,
// after one confirmation that lists them.
func updateAll(cmd *cobra.Command, d Deps, kind domain.ResourceKind, run func(context.Context, domain.ToolID) ([]domain.OpResult, error)) error {
	id, err := requireTool(cmd)
	if err != nil {
		return err
	}
	_, c, err := authorize(cmd.Context(), d, id, kind, domain.ActUpdate)
	if err != nil {
		return err
	}
	report, _, err := d.App.Updates.Report(cmd.Context())
	if err != nil {
		return err
	}
	var refs []string
	for _, it := range report.Items {
		if it.Tool == id && it.Kind == kind && it.State == domain.StateAvailable {
			refs = append(refs, it.Ref)
		}
	}
	if len(refs) == 0 {
		if outputFlag(cmd) == formatJSON {
			return render(d, formatJSON, apidto.List(nil, apidto.OpResultToDTO), nil)
		}
		_, err := fmt.Fprintf(d.Out, "No %s updates are available. Run \"artio update check\" to look again.\n", kind)
		return err
	}
	arg := strings.Join(refs, ", ")
	note := ""
	if kind == domain.KindSkill {
		// The report checks shared-installer skills only.
		note = sharedSkillsWarning
	}
	if err := confirmActionNote(cmd, d, id, c, fmt.Sprintf("Update %d", len(refs)), kind, arg, "", note); err != nil {
		return err
	}
	results, err := run(cmd.Context(), id)
	if len(results) > 0 {
		if perr := printResults(cmd, d, id, true, results); perr != nil && err == nil {
			err = perr
		}
	}
	return err
}
