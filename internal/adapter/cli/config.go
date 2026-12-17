package cli

import (
	"fmt"
	"strconv"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// settingRow is one key/value pair of the settings, in display order.
type settingRow struct{ key, value string }

// settingRows is the single list of settings keys `config get` knows. The
// keys match what SettingsService.Set accepts.
func settingRows(st domain.Settings) []settingRow {
	rows := []settingRow{
		{"port", strconv.Itoa(st.Port)},
		{"update_stale_after", durationText(st.UpdateStaleAfter)},
		{"command_timeout", durationText(st.CommandTimeout)},
	}
	for _, id := range domain.AllToolIDs() {
		o := st.Tools[id]
		p := "tools." + string(id) + "."
		rows = append(rows,
			settingRow{p + "config_dir", o.ConfigDir},
			settingRow{p + "binary", o.Binary},
			settingRow{p + "disabled", strconv.FormatBool(o.Disabled)},
		)
	}
	return rows
}

func durationText(d domain.Duration) string {
	b, _ := d.MarshalText() // never fails
	return string(b)
}

func newConfigCmd(d Deps) *cobra.Command {
	cfg := newGroup("config", "Show or change artio's own settings")
	cfg.AddCommand(
		&cobra.Command{
			Use:   "path",
			Short: "Print the settings file location",
			Args:  noArgs,
			RunE: func(*cobra.Command, []string) error {
				_, err := fmt.Fprintln(d.Out, d.App.Settings.Path())
				return err
			},
		},
		&cobra.Command{
			Use:   "get [key]",
			Short: "Print all settings, or the value of one key",
			Args:  rangeArgs(0, 1),
			RunE: func(cmd *cobra.Command, args []string) error {
				st, err := d.App.Settings.Get(cmd.Context())
				if err != nil {
					return err
				}
				if len(args) == 0 {
					return render(d, outputFlag(cmd), apidto.SettingsToDTO(st, d.App.Settings.Path()), func(w *tabwriter.Writer) {
						header(w, "key", "value")
						for _, r := range settingRows(st) {
							row(w, r.key, r.value)
						}
					})
				}
				for _, r := range settingRows(st) {
					if r.key != args[0] {
						continue
					}
					if outputFlag(cmd) == formatJSON {
						return render(d, formatJSON, r.value, nil)
					}
					_, err := fmt.Fprintln(d.Out, r.value)
					return err
				}
				return usageErr("unknown setting %q", args[0])
			},
		},
		&cobra.Command{
			Use:   "set <key> <value>",
			Short: "Change one setting",
			Args:  exactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := d.App.Settings.Set(cmd.Context(), args[0], args[1]); err != nil {
					return err
				}
				_, err := fmt.Fprintf(d.Out, "%s = %s\n", args[0], args[1])
				return err
			},
		},
	)
	return cfg
}
