package cli

import (
	"context"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func newMCPCmd(d Deps) *cobra.Command {
	m := newGroup("mcp", "Manage MCP servers")
	m.AddCommand(
		newMCPListCmd(d),
		newMCPShowCmd(d),
		newMCPAddCmd(d),
		newMCPEditCmd(d),
		newMCPRemoveCmd(d),
		newMCPToggleCmd(d, true),
		newMCPToggleCmd(d, false),
	)
	return m
}

const showSecretsHelp = "print secret values (env, headers, secret extra fields) instead of masking them" //nolint:gosec // help text, not a credential

// parseKV turns repeated K=V flag values into a map. Errors name the flag
// but never echo the value: a malformed pair may itself be a secret.
func parseKV(flag string, vals []string) (map[string]string, error) {
	out := make(map[string]string, len(vals))
	for _, v := range vals {
		k, val, ok := strings.Cut(v, "=")
		if !ok || k == "" {
			return nil, usageErr("%s: want KEY=VALUE with a non-empty KEY", flag)
		}
		out[k] = val
	}
	return out, nil
}

// checkKeys validates the values of --unset-env and --unset-header.
func checkKeys(flag string, keys []string) error {
	if slices.Contains(keys, "") {
		return usageErr("%s: the key is empty", flag)
	}
	return nil
}

func sortedPairs(m map[string]string) string {
	parts := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, ", ")
}

func mcpTarget(s domain.MCPServer) string {
	if s.Transport == domain.TransportStdio {
		return strings.Join(append([]string{s.Command}, s.Args...), " ")
	}
	return s.URL
}

func newMCPListCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List MCP servers (of every detected tool without --tool)",
		Long:  "List MCP servers. Env and header values, and secret extra fields, are masked unless --show-secrets is given.",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			reveal, _ := cmd.Flags().GetBool("show-secrets")
			return listResource(cmd, d, listSpec[domain.MCPServer, apidto.McpServer]{
				fetch: func(ctx context.Context, id domain.ToolID) ([]domain.MCPServer, error) {
					return d.App.MCP.List(ctx, id, reveal)
				},
				dto:  apidto.MCPServerToDTO,
				cols: []string{"name", "transport", "target", "enabled", "env", "headers"},
				cells: func(s domain.MCPServer) []string {
					return []string{oneLine(s.Name), string(s.Transport), oneLine(mcpTarget(s)), enabledCell(s.Enabled), oneLine(sortedPairs(s.Env)), oneLine(sortedPairs(s.Headers))}
				},
			})
		},
	}
	cmd.Flags().Bool("show-secrets", false, showSecretsHelp)
	return cmd
}

func newMCPShowCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Show one MCP server",
		Long:  "Show one MCP server. Env and header values, and secret extra fields, are masked unless --show-secrets is given.",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := requireTool(cmd)
			if err != nil {
				return err
			}
			reveal, _ := cmd.Flags().GetBool("show-secrets")
			s, err := d.App.MCP.Get(cmd.Context(), id, args[0], reveal)
			if err != nil {
				return err
			}
			return render(d, outputFlag(cmd), apidto.MCPServerToDTO(s), func(w *tabwriter.Writer) {
				row(w, "name", oneLine(s.Name))
				row(w, "transport", string(s.Transport))
				if s.Transport == domain.TransportStdio {
					row(w, "command", oneLine(s.Command))
					row(w, "args", oneLine(strings.Join(s.Args, " ")))
				} else {
					row(w, "url", oneLine(s.URL))
				}
				row(w, "enabled", enabledCell(s.Enabled))
				row(w, "scope", string(s.Scope))
				for _, k := range slices.Sorted(maps.Keys(s.Env)) {
					row(w, "env "+oneLine(k), oneLine(s.Env[k]))
				}
				for _, k := range slices.Sorted(maps.Keys(s.Headers)) {
					row(w, "header "+oneLine(k), oneLine(s.Headers[k]))
				}
			})
		},
	}
	cmd.Flags().Bool("show-secrets", false, showSecretsHelp)
	return cmd
}

// serverOpts holds the values of the flags "mcp add" and "mcp edit" share.
// Repeatable flags are bound straight to slices: reading them back with
// GetStringArray round-trips through CSV, which loses a lone empty value.
type serverOpts struct {
	command, url, transport string
	args, env, header       []string
	unsetEnv, unsetHeader   []string
}

func (o *serverOpts) register(cmd *cobra.Command, edit bool) {
	f := cmd.Flags()
	f.StringVar(&o.command, "command", "", "stdio server: the command to run")
	f.StringArrayVar(&o.args, "arg", nil, "stdio server: an argument for the command (repeatable)")
	f.StringArrayVar(&o.env, "env", nil, "stdio server: an environment variable as KEY=VALUE (repeatable)")
	f.StringVar(&o.url, "url", "", "remote server: the URL")
	f.StringArrayVar(&o.header, "header", nil, "remote server: an HTTP header as KEY=VALUE (repeatable)")
	f.StringVar(&o.transport, "transport", "", "remote server: http, sse or ws (default http)")
	if edit {
		f.StringArrayVar(&o.unsetEnv, "unset-env", nil, "stdio server: delete an environment variable by key (repeatable)")
		f.StringArrayVar(&o.unsetHeader, "unset-header", nil, "remote server: delete an HTTP header by key (repeatable)")
	}
}

// urlTransport validates a --transport value.
func urlTransport(s string) (domain.Transport, error) {
	switch t := domain.Transport(s); t {
	case domain.TransportHTTP, domain.TransportSSE, domain.TransportWS:
		return t, nil
	}
	return "", usageErr("unknown --transport %q (use http, sse or ws)", s)
}

// checkSide rejects flags that do not apply to the transport being built:
// --arg and --env are for stdio servers, --header and --transport for remote
// ones. Silently dropping them would hide a mistake.
func checkSide(cmd *cobra.Command, stdio bool) error {
	f := cmd.Flags()
	var wrong []string
	if stdio {
		wrong = []string{"header", "transport", "unset-header"}
	} else {
		wrong = []string{"arg", "env", "unset-env"}
	}
	for _, name := range wrong {
		if fl := f.Lookup(name); fl != nil && fl.Changed {
			if stdio {
				return usageErr("--%s only applies to --url servers", name)
			}
			return usageErr("--%s only applies to --command servers", name)
		}
	}
	return nil
}

func newMCPAddCmd(d Deps) *cobra.Command {
	var o serverOpts
	cmd := &cobra.Command{
		Use:   "add <name> (--command c [--arg a]... [--env K=V]... | --url u [--header K=V]... [--transport http|sse|ws])",
		Short: "Add an MCP server",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := requireTool(cmd)
			if err != nil {
				return err
			}
			srv, err := o.newServer(cmd, args[0])
			if err != nil {
				return err
			}
			res, err := d.App.MCP.Add(cmd.Context(), id, srv)
			if err != nil {
				return err
			}
			return printResult(cmd, d, id, res)
		},
	}
	o.register(cmd, false)
	return cmd
}

// newServer builds the server "mcp add" creates.
func (o *serverOpts) newServer(cmd *cobra.Command, name string) (domain.MCPServer, error) {
	f := cmd.Flags()
	hasCmd, hasURL := f.Changed("command"), f.Changed("url")
	if hasCmd == hasURL {
		return domain.MCPServer{}, usageErr("give exactly one of --command and --url")
	}
	if err := checkSide(cmd, hasCmd); err != nil {
		return domain.MCPServer{}, err
	}
	srv := domain.MCPServer{Name: name}
	if hasCmd {
		srv.Transport = domain.TransportStdio
		srv.Command, srv.Args = o.command, slices.Clone(o.args)
		env, err := parseKV("--env", o.env)
		if err != nil {
			return domain.MCPServer{}, err
		}
		if len(env) > 0 {
			srv.Env = env
		}
		return srv, nil
	}
	srv.URL = o.url
	srv.Transport = domain.TransportHTTP
	if f.Changed("transport") {
		var err error
		if srv.Transport, err = urlTransport(o.transport); err != nil {
			return domain.MCPServer{}, err
		}
	}
	hdr, err := parseKV("--header", o.header)
	if err != nil {
		return domain.MCPServer{}, err
	}
	if len(hdr) > 0 {
		srv.Headers = hdr
	}
	return srv, nil
}

func newMCPEditCmd(d Deps) *cobra.Command {
	var o serverOpts
	cmd := &cobra.Command{
		Use:   "edit <name> [flags]",
		Short: "Change an MCP server",
		Long: "Change an MCP server. Only the flags you give change anything:\n" +
			"  --env and --header set or override the given keys and keep the others\n" +
			"  --unset-env and --unset-header delete keys\n" +
			"  --arg replaces the whole argument list\n" +
			"  --command or --url switches the server to that transport and clears the other side's fields.",
		Args: exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := requireTool(cmd)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			edit, err := o.parseEdit(cmd)
			if err != nil {
				return err
			}
			_, c, err := authorize(ctx, d, id, domain.KindMCP, domain.ActEdit)
			if err != nil {
				return err
			}
			// The server comes back masked; the service restores masked
			// values on Update, so unchanged secrets survive the round trip.
			cur, err := d.App.MCP.Get(ctx, id, args[0], false)
			if err != nil {
				return err
			}
			srv, err := edit.apply(cmd, cur)
			if err != nil {
				return err
			}
			if err := confirmAction(cmd, d, id, c, "Edit", domain.KindMCP, args[0], ""); err != nil {
				return err
			}
			res, err := d.App.MCP.Update(ctx, id, srv)
			if err != nil {
				return err
			}
			return printResult(cmd, d, id, res)
		},
	}
	o.register(cmd, true)
	return cmd
}

// mcpEdit is a validated "mcp edit" request.
type mcpEdit struct {
	*serverOpts
	env, header map[string]string
}

func (o *serverOpts) parseEdit(cmd *cobra.Command) (mcpEdit, error) {
	f := cmd.Flags()
	e := mcpEdit{serverOpts: o}
	if f.Changed("command") && f.Changed("url") {
		return e, usageErr("give at most one of --command and --url")
	}
	changed := false
	for _, name := range []string{"command", "arg", "env", "url", "header", "transport", "unset-env", "unset-header"} {
		changed = changed || f.Changed(name)
	}
	if !changed {
		return e, usageErr("nothing to change: give at least one flag")
	}
	var err error
	if e.env, err = parseKV("--env", o.env); err != nil {
		return e, err
	}
	if e.header, err = parseKV("--header", o.header); err != nil {
		return e, err
	}
	if err = checkKeys("--unset-env", o.unsetEnv); err != nil {
		return e, err
	}
	if err = checkKeys("--unset-header", o.unsetHeader); err != nil {
		return e, err
	}
	return e, nil
}

// apply returns cur with the changed flags applied.
func (e mcpEdit) apply(cmd *cobra.Command, cur domain.MCPServer) (domain.MCPServer, error) {
	f := cmd.Flags()
	srv := cur
	switch {
	case f.Changed("command"):
		srv.Transport = domain.TransportStdio
		srv.Command = e.command
		srv.URL, srv.Headers = "", nil
	case f.Changed("url"):
		if srv.Transport == domain.TransportStdio {
			srv.Transport = domain.TransportHTTP
		}
		srv.URL = e.url
		srv.Command, srv.Args, srv.Env = "", nil, nil
	}
	if f.Changed("transport") {
		if srv.Transport == domain.TransportStdio {
			return srv, usageErr("--transport only applies to --url servers")
		}
		var err error
		if srv.Transport, err = urlTransport(e.transport); err != nil {
			return srv, err
		}
	}
	if err := checkSide(cmd, srv.Transport == domain.TransportStdio); err != nil {
		return srv, err
	}
	if f.Changed("arg") {
		srv.Args = slices.Clone(e.args)
	}
	srv.Env = patch(srv.Env, e.env, e.unsetEnv)
	srv.Headers = patch(srv.Headers, e.header, e.unsetHeader)
	return srv, nil
}

// patch sets and deletes keys on a copy of m; an empty result is nil.
func patch(m, set map[string]string, unset []string) map[string]string {
	out := maps.Clone(m)
	if out == nil {
		out = map[string]string{}
	}
	maps.Copy(out, set)
	for _, k := range unset {
		delete(out, k)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func newMCPRemoveCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove an MCP server",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return destructive(cmd, d, domain.KindMCP, domain.ActRemove, "Remove", args[0],
				func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
					return d.App.MCP.Remove(ctx, id, args[0])
				})
		},
	}
}

func newMCPToggleCmd(d Deps, enable bool) *cobra.Command {
	use, short := "disable <name>", "Disable an MCP server"
	if enable {
		use, short = "enable <name>", "Enable an MCP server"
	}
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return simple(cmd, d, func(ctx context.Context, id domain.ToolID) (domain.OpResult, error) {
				return d.App.MCP.SetEnabled(ctx, id, args[0], enable)
			})
		},
	}
}
