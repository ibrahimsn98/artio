package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func newMarketplaceCmd(d Deps) *cobra.Command {
	m := newGroup("marketplace", "Manage plugin marketplaces")
	m.AddCommand(
		newMarketplaceListCmd(d),
		newMarketplaceAddCmd(d),
		newMarketplaceRemoveCmd(d),
		newMarketplaceUpdateCmd(d),
		newMarketplaceSetSourceCmd(d),
	)
	return m
}

func sourceCell(s domain.MarketplaceSource) string {
	v := string(s.Type) + ":" + s.Value
	if s.Ref != "" {
		v += "@" + s.Ref
	}
	return oneLine(v)
}

func newMarketplaceListCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List marketplaces (of every detected tool without --tool)",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listResource(cmd, d, listSpec[domain.Marketplace, apidto.Marketplace]{
				fetch: d.App.Marketplaces.List,
				dto:   apidto.MarketplaceToDTO,
				cols:  []string{"name", "source", "location", "updated", "auto-update"},
				cells: func(m domain.Marketplace) []string {
					return []string{oneLine(m.Name), sourceCell(m.Source), oneLine(m.Location), dateCell(m.LastUpdated), yesNo(m.AutoUpdate)}
				},
			})
		},
	}
}

func newMarketplaceAddCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <source>",
		Short: "Add a marketplace",
		Long: "Add a marketplace from a GitHub repository (owner/repo), a git URL, an\n" +
			"http(s) URL of a marketplace.json, or a local directory. Pass --type when\n" +
			"the type cannot be inferred from <source>.",
		Args: exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := requireTool(cmd)
			if err != nil {
				return err
			}
			src, err := sourceFromArgs(cmd, args[0], refTaker(cmd.Context(), d, id, domain.ActAdd))
			if err != nil {
				return err
			}
			res, err := d.App.Marketplaces.Add(cmd.Context(), id, src)
			if err != nil {
				return err
			}
			return printResult(cmd, d, id, res)
		},
	}
	cmd.Flags().String("type", "", "source type: github, git, url or local (default: inferred)")
	cmd.Flags().String("ref", "", "branch, tag or commit to track")
	return cmd
}

// sourceFromArgs builds the marketplace source of "marketplace add" and
// "marketplace set-source". takesRef says whether the tool's command has a
// place for a branch, tag or commit; it is asked only to word a hint.
func sourceFromArgs(cmd *cobra.Command, arg string, takesRef func() bool) (domain.MarketplaceSource, error) {
	var typ domain.SourceType
	if t, _ := cmd.Flags().GetString("type"); t != "" {
		typ = domain.SourceType(t)
		switch typ {
		case domain.SourceGitHub, domain.SourceGit, domain.SourceURL, domain.SourceLocal:
		default:
			return domain.MarketplaceSource{}, usageErr("unknown --type %q (use github, git, url or local)", t)
		}
	}
	if err := refAfterHash(arg, typ, takesRef); err != nil {
		return domain.MarketplaceSource{}, err
	}
	if typ == "" {
		typ = inferSourceType(arg)
	}
	if typ == "" {
		return domain.MarketplaceSource{}, usageErr("cannot infer the source type of %s; pass --type github|git|url|local", arg)
	}
	value := arg
	if typ == domain.SourceLocal {
		var err error
		if value, err = absLocalPath(cmd, arg); err != nil {
			return domain.MarketplaceSource{}, err
		}
	}
	ref, _ := cmd.Flags().GetString("ref")
	return domain.MarketplaceSource{Type: typ, Value: value, Ref: ref}, nil
}

// refAfterHash refuses Claude Code's own way of giving a branch,
// "owner/repo#beta", when arg is read as a GitHub repository (typ is github
// or not given). A tool that takes a branch, tag or commit is told to pass it
// with --ref, the one way artio takes one; any other, to give the repository
// alone.
func refAfterHash(arg string, typ domain.SourceType, takesRef func() bool) error {
	repo, ref, ok := strings.Cut(arg, "#")
	if !ok || (typ != "" && typ != domain.SourceGitHub) ||
		(domain.MarketplaceSource{Type: domain.SourceGitHub, Value: repo}).Validate() != nil {
		return nil
	}
	if !takesRef() {
		return usageErr("%s: give the repository as owner/repo", arg)
	}
	// The example names what follows the "#" only when --ref takes it as is.
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsFunc(ref, func(r rune) bool {
		return r == '#' || unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		ref = "<branch>"
	}
	return usageErr("%s: pass the branch, tag or commit with --ref, as in: %s --ref %s", arg, repo, ref)
}

// refTaker reports, when called, whether tool id's command for action on
// marketplaces has a place for a branch, tag or commit, as the web UI's
// takesRef does. A tool that can't be read counts as having none.
func refTaker(ctx context.Context, d Deps, id domain.ToolID, action domain.Action) func() bool {
	return func() bool {
		tool, err := d.App.Tools.Get(ctx, id)
		return err == nil && strings.Contains(tool.Capabilities.Get(domain.KindMarketplace, action).Command, "<ref>")
	}
}

// homeDir returns --home, else the user's home directory.
func homeDir(cmd *cobra.Command) (string, error) {
	if home, _ := cmd.Flags().GetString("home"); home != "" {
		return home, nil
	}
	return os.UserHomeDir()
}

// absLocalPath expands a leading "~/" against --home (the user's home
// directory when unset) and makes a relative path absolute.
func absLocalPath(cmd *cobra.Command, p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := homeDir(cmd)
		if err != nil {
			return "", usageErr("cannot expand ~ in %s: %v (use --home DIR)", p, err)
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", usageErr("cannot resolve %s: %v", p, err)
	}
	return abs, nil
}

func newMarketplaceRemoveCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a marketplace",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return destructive(cmd, d, domain.KindMarketplace, domain.ActRemove, "Remove", args[0],
				func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
					return d.App.Marketplaces.Remove(ctx, id, args[0])
				})
		},
	}
}

func newMarketplaceUpdateCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "update <name>",
		Short: "Refresh a marketplace from its source",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return destructive(cmd, d, domain.KindMarketplace, domain.ActUpdate, "Update", args[0],
				func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
					return d.App.Marketplaces.Update(ctx, id, args[0])
				})
		},
	}
}

func newMarketplaceSetSourceCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-source <name> <source>",
		Short: "Move a marketplace to a new source",
		Long: "Move a marketplace to a new source, such as the new address of a repository\n" +
			"that moved, keeping the plugins installed from it. <source> is read as for\n" +
			"\"marketplace add\". Nothing changes unless the marketplace at <source> has\n" +
			"the same name. --ref moves it to a branch, tag or commit, where the tool\n" +
			"supports that. Without --ref it follows the default branch.",
		Args: exactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := requireTool(cmd)
			if err != nil {
				return err
			}
			name := args[0]
			src, err := sourceFromArgs(cmd, args[1], refTaker(cmd.Context(), d, id, domain.ActEdit))
			if err != nil {
				return err
			}
			_, c, err := authorize(cmd.Context(), d, id, domain.KindMarketplace, domain.ActEdit)
			if err != nil {
				return err
			}
			var from string
			if src.Ref == "" {
				from = currentRef(cmd.Context(), d, id, name)
			}
			if err := confirmOrAbort(cmd.Context(), d, yesFlag(cmd), setSourcePrompt(id, c, name, from, src)); err != nil {
				return err
			}
			res, err := d.App.Marketplaces.SetSource(cmd.Context(), id, name, src)
			if err != nil {
				return err
			}
			return printResult(cmd, d, id, res)
		},
	}
	cmd.Flags().String("type", "", "source type: github, git, url or local (default: inferred)")
	cmd.Flags().String("ref", "", "branch, tag or commit to track")
	return cmd
}

// currentRef is the branch, tag or commit marketplace name follows now, or ""
// for its default branch. It is only for the prompt: a marketplace that can't
// be read gets no note, and SetSource reports what is wrong with it.
func currentRef(ctx context.Context, d Deps, id domain.ToolID, name string) string {
	ms, err := d.App.Marketplaces.List(ctx, id)
	if err != nil {
		return ""
	}
	for _, m := range ms {
		if m.Name == name {
			return m.Source.Ref
		}
	}
	return ""
}

// setSourcePrompt asks before moving a marketplace, naming every step: the
// file the capability edits first, if any, then its command with the name,
// the new source and its ref filled in. from is the ref the marketplace
// follows now, named when the move leaves it for the default branch.
func setSourcePrompt(id domain.ToolID, c domain.Capability, name, from string, src domain.MarketplaceSource) string {
	run := strings.NewReplacer("<name>", name, "<source>", src.Value, "<ref>", src.Ref).Replace(withRefGroup(c.Command, src.Ref != ""))
	effect := "This will run: " + run + "."
	if c.File != "" {
		effect = "This will edit " + c.File + ", then run: " + run + "."
	}
	target := src.Value
	switch {
	case src.Ref != "":
		target += " at " + src.Ref
	case from != "":
		target += ", on its default branch instead of " + from
	}
	return fmt.Sprintf("Move marketplace %q in %s to %s. %s Continue?", name, id.DisplayName(), target, oneLine(effect))
}
