package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// settingRow is one key/value pair of the settings, in display order.
type settingRow struct{ key, value string }

// settingRows lists every key app.SettingKeys knows with its current value.
func settingRows(st domain.Settings) []settingRow {
	keys := app.SettingKeys()
	rows := make([]settingRow, 0, len(keys))
	for _, k := range keys {
		v, _ := app.SettingValue(st, k) // every listed key is valid
		rows = append(rows, settingRow{k, v})
	}
	return rows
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
				v, err := app.SettingValue(st, args[0])
				if err != nil {
					return err
				}
				if outputFlag(cmd) == formatJSON {
					return render(d, formatJSON, v, nil)
				}
				_, err = fmt.Fprintln(d.Out, v)
				return err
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
