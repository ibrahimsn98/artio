package cli

import (
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func newToolsCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "tools",
		Short: "List supported coding agents and whether they are detected",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			tools, err := d.App.Tools.List(cmd.Context())
			if err != nil {
				return err
			}
			// Without a home directory, displayDir is configDir unchanged.
			home, _ := homeDir(cmd)
			dto := apidto.List(tools, func(t domain.Tool) apidto.Tool { return apidto.ToolToDTO(t, home) })
			return render(d, outputFlag(cmd), dto, func(w *tabwriter.Writer) {
				header(w, "id", "name", "detected", "config dir", "version", "binary")
				for _, t := range tools {
					row(w, string(t.ID), t.Name, yesNo(t.Detected), t.ConfigDir, t.Version, t.Binary)
				}
			})
		},
	}
}
