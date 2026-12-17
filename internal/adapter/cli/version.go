package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/buildinfo"
)

func newVersionCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the artio version",
		Args:  noArgs,
		RunE: func(*cobra.Command, []string) error {
			_, err := fmt.Fprintln(d.Out, buildinfo.String())
			return err
		},
	}
}
