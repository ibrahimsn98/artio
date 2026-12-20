package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func newUpdateCmd(d Deps) *cobra.Command {
	u := newGroup("update", "Check for updates")
	u.AddCommand(newUpdateCheckCmd(d), newUpdateListCmd(d))
	return u
}

const updateAllHelp = "also list items with an unknown state and checks that failed"

func newUpdateCheckCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check plugins and skills for updates",
		Long: "Query the update sources of every detected tool (or of --tool) and list what\n" +
			"has an update available. With --all, items whose state could not be\n" +
			"determined and checks that failed are listed too. With -o json the whole\n" +
			"report is printed, the other tools' cached items included, as the HTTP\n" +
			"API's GET /updates prints it.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			id, set, err := toolFlag(cmd)
			if err != nil {
				return err
			}
			var ids []domain.ToolID
			if set {
				ids = []domain.ToolID{id}
			}
			report, err := d.App.Updates.Check(cmd.Context(), ids...)
			if err != nil {
				return err
			}
			stale, err := d.App.Updates.Stale(cmd.Context(), report)
			if err != nil {
				return err
			}
			return renderUpdates(d, cmd, report, stale, "")
		},
	}
	cmd.Flags().Bool("all", false, updateAllHelp)
	return cmd
}

func newUpdateListCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the updates the last check found",
		Long: "List what the last update check (artio update check, or the web UI) found,\n" +
			"from the cache, without querying any update source. The table says when\n" +
			"the report is stale. --tool and --all narrow the table as for check; with\n" +
			"-o json the whole report is printed with its stale flag, as the HTTP API's\n" +
			"GET /updates prints it.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			report, stale, err := d.App.Updates.Report(cmd.Context())
			if err != nil {
				return err
			}
			id, set, err := toolFlag(cmd)
			if err != nil {
				return err
			}
			note := staleNote(report, stale)
			if set { // that tool may have been checked on its own since
				part := report.For(id)
				partStale, err := d.App.Updates.Stale(cmd.Context(), part)
				if err != nil {
					return err
				}
				note = staleNote(part, partStale)
			}
			return renderUpdates(d, cmd, report, stale, note)
		},
	}
	cmd.Flags().Bool("all", false, updateAllHelp)
	return cmd
}

// staleNote is the line "update list" prints above the table when the
// cached report may be out of date, or "" when it is fresh.
func staleNote(report domain.UpdateReport, stale bool) string {
	switch {
	case report.CheckedAt.IsZero() && len(report.Items) > 0:
		return `Not every tool has been checked yet; run "artio update check".`
	case report.CheckedAt.IsZero():
		return `No update check has run yet; run "artio update check".`
	case stale:
		return fmt.Sprintf("Last checked %s, so this may be out of date; run \"artio update check\" to refresh.",
			report.CheckedAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	return ""
}

// unanswered reports whether a check of an item ended without knowing if
// there is an update.
func unanswered(it domain.UpdateStatus) bool {
	return it.State == domain.StateUnknown || it.State == domain.StateError
}

// updateSummary is the line under the table, in the web UI's words: what the
// check of items came to, shown of them being listed. It is "" when the table
// says it all. Unanswered items never count as up to date.
func updateSummary(items []domain.UpdateStatus, shown int, all bool) string {
	missed := 0
	for _, it := range items {
		if unanswered(it) {
			missed++
		}
	}
	switch {
	case len(items) == 0:
		return "Nothing to check."
	case shown > 0 && (all || missed == 0):
		return ""
	case missed == 0:
		return "Everything is up to date."
	}
	noun := "items"
	if len(items) == 1 {
		noun = "item"
	}
	line := fmt.Sprintf("Couldn't check %d of %d %s; add --all to see why.", missed, len(items), noun)
	if shown == 0 && missed < len(items) {
		line = "No updates found. " + line
	}
	return line
}

// renderUpdates prints report for "update check" and "update list". JSON is
// the whole report with its stale flag, as GET /updates returns it: the
// --tool filter applies to the table only. The table starts with note,
// when there is one, then lists the items with an update available (with
// --all, also those whose state is unknown or whose check failed), and ends
// with what the list alone does not say.
func renderUpdates(d Deps, cmd *cobra.Command, report domain.UpdateReport, stale bool, note string) error {
	id, set, err := toolFlag(cmd)
	if err != nil {
		return err
	}
	all, _ := cmd.Flags().GetBool("all")
	listed := report
	if set {
		listed = report.For(id)
	}
	var shown []domain.UpdateStatus
	for _, it := range listed.Items {
		if it.State == domain.StateAvailable || all && unanswered(it) {
			shown = append(shown, it)
		}
	}
	return render(d, outputFlag(cmd), apidto.UpdateReportToDTO(report, stale), func(w *tabwriter.Writer) {
		if note != "" {
			_, _ = fmt.Fprintln(w, note)
			if listed.CheckedAt.IsZero() && len(shown) == 0 {
				return // nothing was checked, so nothing is up to date either
			}
		}
		switch {
		case len(shown) == 0:
		case all:
			header(w, "tool", "kind", "ref", "current", "latest", "state", "error")
		default:
			header(w, "tool", "kind", "ref", "current", "latest")
		}
		for _, it := range shown {
			cells := []string{string(it.Tool), string(it.Kind), oneLine(it.Ref), oneLine(it.Current), oneLine(it.Latest)}
			if all {
				cells = append(cells, string(it.State), oneLine(it.Error))
			}
			row(w, cells...)
		}
		if line := updateSummary(listed.Items, len(shown), all); line != "" {
			_, _ = fmt.Fprintln(w, line)
		}
	})
}
