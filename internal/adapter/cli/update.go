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
	u.AddCommand(newUpdateCheckCmd(d))
	return u
}

func newUpdateCheckCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check plugins and skills for updates",
		Long: "Query the update sources of every detected tool (or of --tool) and list what\n" +
			"has an update available. With --all, items whose state could not be\n" +
			"determined and checks that failed are listed too.",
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
			if set {
				// The report is merged with the cache of the other tools.
				kept := report.Items[:0:0]
				for _, it := range report.Items {
					if it.Tool == id {
						kept = append(kept, it)
					}
				}
				report.Items = kept
			}
			all, _ := cmd.Flags().GetBool("all")
			var shown []domain.UpdateStatus
			for _, it := range report.Items {
				if it.State == domain.StateAvailable || all && (it.State == domain.StateUnknown || it.State == domain.StateError) {
					shown = append(shown, it)
				}
			}
			return render(d, outputFlag(cmd), apidto.UpdateReportToDTO(report, false), func(w *tabwriter.Writer) {
				if len(shown) == 0 {
					_, _ = fmt.Fprintln(w, "Everything is up to date.")
					return
				}
				if all {
					header(w, "tool", "kind", "ref", "current", "latest", "state", "error")
				} else {
					header(w, "tool", "kind", "ref", "current", "latest")
				}
				for _, it := range shown {
					cells := []string{string(it.Tool), string(it.Kind), oneLine(it.Ref), oneLine(it.Current), oneLine(it.Latest)}
					if all {
						cells = append(cells, string(it.State), oneLine(it.Error))
					}
					row(w, cells...)
				}
			})
		},
	}
	cmd.Flags().Bool("all", false, "also list items with an unknown state and checks that failed")
	return cmd
}
