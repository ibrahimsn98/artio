package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// Output formats accepted by --output.
const (
	formatTable = "table"
	formatJSON  = "json"
)

// Deps are the collaborators every command needs. cmd/artio builds them; tests
// substitute fakes.
type Deps struct {
	App   *app.App
	Out   io.Writer
	Err   io.Writer
	In    io.Reader
	IsTTY bool // whether In is an interactive terminal
	// Serve runs the web UI until ctx is cancelled. cmd/artio points it at
	// the HTTP adapter; "artio serve" fails when it is nil.
	Serve func(ctx context.Context, r ServeRequest) error
}

// NewRootCmd builds the artio command tree.
func NewRootCmd(d Deps) *cobra.Command {
	root := &cobra.Command{
		Use:           "artio",
		Short:         "Manage marketplaces, plugins, skills and MCP servers for local coding agents",
		SilenceUsage:  true,
		SilenceErrors: true,
		// Arbitrary so cobra does not return its own unknown-command error;
		// RunE reports it as a usage error.
		Args: cobra.ArbitraryArgs,
		RunE: groupRunE,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkFormat(outputFlag(cmd)); err != nil {
				return err
			}
			_, _, err := toolFlag(cmd)
			return err
		},
	}
	root.SetOut(d.Out)
	root.SetErr(d.Err)
	root.SetIn(d.In)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return fmt.Errorf("%w: %w", domain.ErrInvalidArgument, err)
	})

	f := root.PersistentFlags()
	f.String("tool", "", "target tool: claude-code, codex, omp, opencode or pi")
	f.StringP("output", "o", formatTable, "output format: table or json")
	f.Bool("yes", false, "assume yes for confirmation prompts")
	f.Bool("no-color", false, "disable colored output (output is currently never colored)")
	f.String("home", "", "use DIR as home directory")
	_ = f.MarkHidden("home") // read by cmd/artio before adapters are built

	root.AddCommand(
		newVersionCmd(d),
		newToolsCmd(d),
		newConfigCmd(d),
		newServeCmd(d),
		newMarketplaceCmd(d),
		newPluginCmd(d),
		newSkillCmd(d),
		newMCPCmd(d),
		newUpdateCmd(d),
	)
	return root
}

func outputFlag(cmd *cobra.Command) string {
	v, _ := cmd.Flags().GetString("output")
	return v
}

func yesFlag(cmd *cobra.Command) bool {
	v, _ := cmd.Flags().GetBool("yes")
	return v
}

// toolFlag returns the --tool value. set is false when the flag is empty.
func toolFlag(cmd *cobra.Command) (id domain.ToolID, set bool, err error) {
	v, _ := cmd.Flags().GetString("tool")
	if v == "" {
		return "", false, nil
	}
	id, err = domain.ParseToolID(v)
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// requireTool is toolFlag for commands that cannot run without --tool.
func requireTool(cmd *cobra.Command) (domain.ToolID, error) {
	id, set, err := toolFlag(cmd)
	if err != nil {
		return "", err
	}
	if !set {
		return "", fmt.Errorf("%w: --tool is required", domain.ErrInvalidArgument)
	}
	return id, nil
}
