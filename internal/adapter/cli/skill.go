package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// A shared-installer skill lives once in ~/.agents/skills and every tool
// links it, so an update changes it for all of them; the prompt says so.
const (
	sharedSkillWarning  = "Shared skill: updating it affects every tool that links it."
	sharedSkillsWarning = "Shared skills: updating them affects every tool that links them."
)

func newSkillCmd(d Deps) *cobra.Command {
	s := newGroup("skill", "Manage skills")
	s.AddCommand(
		newSkillListCmd(d),
		newSkillShowCmd(d),
		newSkillDeleteCmd(d),
		newSkillUpdateCmd(d),
	)
	return s
}

func newSkillListCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List skills (of every detected tool without --tool)",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listResource(cmd, d, listSpec[domain.Skill, apidto.Skill]{
				fetch: d.App.Skills.List,
				dto:   apidto.SkillToDTO,
				cols:  []string{"name", "origin", "enabled", "read-only", "description"},
				cells: func(s domain.Skill) []string {
					return []string{oneLine(s.Name), string(s.Origin), enabledCell(s.Enabled), yesNo(s.ReadOnly), oneLine(s.Description)}
				},
			})
		},
	}
}

func newSkillShowCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Show a skill's metadata and SKILL.md body",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := requireTool(cmd)
			if err != nil {
				return err
			}
			sk, err := d.App.Skills.Get(cmd.Context(), id, args[0])
			if err != nil {
				return err
			}
			format := outputFlag(cmd)
			if err := render(d, format, apidto.SkillDetailToDTO(sk), func(w *tabwriter.Writer) {
				row(w, "name", oneLine(sk.Name))
				row(w, "description", oneLine(sk.Description))
				row(w, "origin", string(sk.Origin))
				row(w, "scope", string(sk.Scope))
				row(w, "path", oneLine(sk.Path))
				if sk.Symlink {
					row(w, "symlink to", oneLine(sk.Target))
				}
				if sk.PluginID != "" {
					row(w, "plugin", oneLine(sk.PluginID))
				}
				if sk.Source != nil {
					row(w, "source", oneLine(strings.TrimSpace(sk.Source.Repo+" "+sk.Source.URL)))
					row(w, "commit", oneLine(sk.Source.Commit))
				}
				row(w, "enabled", enabledCell(sk.Enabled))
				row(w, "read-only", yesNo(sk.ReadOnly))
			}); err != nil {
				return err
			}
			if format != formatTable {
				return nil
			}
			_, err = fmt.Fprintf(d.Out, "\n%s", ensureNewline(stripControl(sk.Body)))
			return err
		},
	}
}

func ensureNewline(s string) string {
	if s != "" && !strings.HasSuffix(s, "\n") {
		return s + "\n"
	}
	return s
}

func newSkillDeleteCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a skill",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := requireTool(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			_, c, err := authorize(ctx, d, id, domain.KindSkill, domain.ActRemove)
			if err != nil {
				return err
			}
			// Look the skill up first: a missing or read-only skill must
			// fail before the user is asked, and its real path goes in the prompt.
			sk, err := d.App.Skills.Get(ctx, id, args[0])
			if err != nil {
				return err
			}
			if sk.ReadOnly {
				return fmt.Errorf("skill %q: %w", args[0], domain.ErrReadOnly)
			}
			if err := confirmAction(cmd, d, id, c, "Delete", domain.KindSkill, args[0], sk.Path); err != nil {
				return err
			}
			res, err := d.App.Skills.Delete(ctx, id, args[0])
			if err != nil {
				return err
			}
			return printResult(cmd, d, id, res)
		},
	}
}

func newSkillUpdateCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <name> | --all",
		Short: "Update a skill, or every skill with an available update",
		Long: "Update one skill from its source, or with --all every skill the last\n" +
			"\"artio update check\" found an update for.",
		Args: rangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			all, _ := cmd.Flags().GetBool("all")
			if all == (len(args) == 1) {
				return usageErr("give a skill name or --all, not both and not neither")
			}
			if all {
				return updateAll(cmd, d, domain.KindSkill, d.App.Skills.UpdateAll)
			}
			return updateSkill(cmd, d, args[0])
		},
	}
	cmd.Flags().Bool("all", false, "update every skill with an available update")
	return cmd
}

// updateSkill is destructive for one skill, looked up first so that a shared
// skill's prompt warns that the update reaches every tool that links it.
func updateSkill(cmd *cobra.Command, d Deps, name string) error {
	id, err := requireTool(cmd)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	_, c, err := authorize(ctx, d, id, domain.KindSkill, domain.ActUpdate)
	if err != nil {
		return err
	}
	sk, err := d.App.Skills.Get(ctx, id, name)
	if err != nil {
		return err
	}
	note := ""
	if sk.Origin == domain.OriginShared {
		note = sharedSkillWarning
	}
	if err := confirmActionNote(cmd, d, id, c, "Update", domain.KindSkill, name, "", note); err != nil {
		return err
	}
	res, err := d.App.Skills.Update(ctx, id, name)
	if err != nil {
		return err
	}
	return printResult(cmd, d, id, res)
}
