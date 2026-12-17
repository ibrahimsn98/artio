package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// ServeRequest is what "artio serve" asks Deps.Serve to run. The command
// only resolves it; binding, the session token, the browser and shutdown
// belong to the HTTP adapter, which cli must not import.
type ServeRequest struct {
	// Port is the first port to try: --port, else the settings, else 7777.
	Port int
	// NoOpen skips opening the browser.
	NoOpen bool
	// Dev trusts the Vite dev server; only dev builds accept it.
	Dev bool
}

func newServeCmd(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the web UI on 127.0.0.1",
		Long: "Start the web UI and its API on 127.0.0.1 and print a one-time login URL.\n" +
			"The URL logs in the first browser that opens it; that browser may reopen it,\n" +
			"any other is refused (restart artio serve for a new one). The URL is opened\n" +
			"for you, which puts it on the opener's command line; on shared machines use\n" +
			"--no-open and paste the URL yourself.\n" +
			"If the port is busy, the next 20 ports are tried. Ctrl-C stops the server.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if d.Serve == nil {
				return errors.New("serve is not available: no HTTP server is wired in")
			}
			f := cmd.Flags()
			port, _ := f.GetInt("port")
			if f.Changed("port") {
				if port < 1 || port > 65535 {
					return usageErr("--port %d out of range 1..65535", port)
				}
			} else {
				st, err := d.App.Settings.Get(cmd.Context())
				if err != nil {
					return err
				}
				port = st.Port
				if port == 0 {
					port = domain.DefaultPort
				}
			}
			noOpen, _ := f.GetBool("no-open")
			dev, _ := f.GetBool("dev")
			return d.Serve(cmd.Context(), ServeRequest{Port: port, NoOpen: noOpen, Dev: dev})
		},
	}
	f := cmd.Flags()
	f.Int("port", 0, "port to listen on (default: the port setting, else 7777)")
	f.Bool("no-open", false, "do not open the browser")
	f.Bool("dev", false, "also trust the Vite dev server on localhost:5173 (dev builds only)")
	return cmd
}
