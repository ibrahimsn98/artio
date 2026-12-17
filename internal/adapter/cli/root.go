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
	// SettingsErr is why artio's settings file failed to load, nil when it
	// loaded.
	SettingsErr error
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
			if _, _, err := toolFlag(cmd); err != nil {
				return err
			}
			return checkSettings(cmd, d.SettingsErr)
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

// settingsFree are the top-level commands that run whatever state the
// settings file is in: "config" reads and shows it (and reports its error
// itself), the others do not depend on it.
var settingsFree = map[string]bool{
	"config": true, "version": true, "help": true, "completion": true,
	cobra.ShellCompRequestCmd: true, cobra.ShellCompNoDescRequestCmd: true,
}

// checkSettings fails closed: when the settings file failed to load
// (loadErr), a command that acts on the tools refuses to run rather than
// run with the defaults, which could hit a tool the user disabled or the
// wrong config directory. The settings-free commands, and groups that only
// print help, still run. The error exits with code 2, like other invalid
// input, whatever loadErr wraps.
func checkSettings(cmd *cobra.Command, loadErr error) error {
	if loadErr == nil || cmd.HasSubCommands() {
		return nil
	}
	top := cmd
	for top.HasParent() && top.Parent().HasParent() {
		top = top.Parent()
	}
	if settingsFree[top.Name()] {
		return nil
	}
	return invalidSettingsError{loadErr}
}

// invalidSettingsError is checkSettings' refusal.
type invalidSettingsError struct{ err error }

func (e invalidSettingsError) Error() string {
	return fmt.Sprintf("settings file is invalid: %v; fix or remove it (artio config path prints where it is)", e.err)
}

func (e invalidSettingsError) Unwrap() []error { return []error{domain.ErrInvalidArgument, e.err} }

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
