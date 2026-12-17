package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func newPluginCmd(d Deps) *cobra.Command {
	p := newGroup("plugin", "Manage plugins")
	p.AddCommand(
		newPluginListCmd(d),
		newPluginInstallCmd(d),
		newPluginUninstallCmd(d),
		newPluginToggleCmd(d, true),
		newPluginToggleCmd(d, false),
		newPluginUpdateCmd(d),
	)
	return p
}

func newPluginListCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List installed plugins (of every detected tool without --tool)",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if avail, _ := cmd.Flags().GetBool("available"); avail {
				return listResource(cmd, d, listSpec[domain.CatalogEntry, apidto.CatalogEntry]{
					fetch: d.App.Plugins.Catalog,
					dto:   apidto.CatalogEntryToDTO,
					cols:  []string{"name", "marketplace", "version", "category", "installed", "description"},
					cells: func(e domain.CatalogEntry) []string {
						return []string{oneLine(e.Name), oneLine(e.Marketplace), oneLine(e.Version), oneLine(e.Category), yesNo(e.Installed), oneLine(e.Description)}
					},
				})
			}
			return listResource(cmd, d, listSpec[domain.Plugin, apidto.Plugin]{
				fetch: d.App.Plugins.List,
				dto:   apidto.PluginToDTO,
				cols:  []string{"id", "version", "enabled", "marketplace", "scope", "updated"},
				cells: func(p domain.Plugin) []string {
					return []string{oneLine(p.ID), oneLine(p.Version), enabledCell(p.Enabled), oneLine(p.Marketplace), string(p.Scope), dateCell(p.UpdatedAt)}
				},
			})
		},
	}
	cmd.Flags().Bool("available", false, "list the plugins the marketplaces offer instead of the installed ones")
	return cmd
}

func newPluginInstallCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "install <id>",
		Short: "Install a plugin (id is name@marketplace)",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return simple(cmd, d, func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
				return d.App.Plugins.Install(ctx, id, args[0])
			})
		},
	}
}

func newPluginUninstallCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall <id>",
		Short: "Uninstall a plugin",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return destructive(cmd, d, domain.KindPlugin, domain.ActRemove, "Uninstall", args[0],
				func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
					return d.App.Plugins.Uninstall(ctx, id, args[0])
				})
		},
	}
}

func newPluginToggleCmd(d Deps, enable bool) *cobra.Command {
	use, short := "disable <id>", "Disable a plugin"
	if enable {
		use, short = "enable <id>", "Enable a plugin"
	}
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return simple(cmd, d, func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
				return d.App.Plugins.SetEnabled(ctx, id, args[0], enable)
			})
		},
	}
}

func newPluginUpdateCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <id> | --all",
		Short: "Update a plugin, or every plugin with an available update",
		Long: "Update one plugin, or with --all every plugin the last \"artio update check\"\n" +
			"found an update for.",
		Args: rangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			all, _ := cmd.Flags().GetBool("all")
			if all == (len(args) == 1) {
				return usageErr("give a plugin id or --all, not both and not neither")
			}
			if all {
				return updateAll(cmd, d, domain.KindPlugin, d.App.Plugins.UpdateAll)
			}
			return destructive(cmd, d, domain.KindPlugin, domain.ActUpdate, "Update", args[0],
				func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
					return d.App.Plugins.Update(ctx, id, args[0])
				})
		},
	}
	cmd.Flags().Bool("all", false, "update every plugin with an available update")
	return cmd
}
