// Command artio manages marketplaces, plugins, skills and MCP servers for
// local coding agents. It is the composition root: the only place that wires
// concrete adapters to the application services.
package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/cli"
	"github.com/ibrahimsn98/artio/internal/adapter/httpapi"
	"github.com/ibrahimsn98/artio/internal/adapter/remote"
	"github.com/ibrahimsn98/artio/internal/adapter/store/jsonfile"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/claudecode"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/codex"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/omp"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/opencode"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/pi"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/web"
)

func main() {
	stdinTTY := false
	if fi, err := os.Stdin.Stat(); err == nil {
		stdinTTY = fi.Mode()&os.ModeCharDevice != 0
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, stdinTTY, os.Getenv))
}

// run builds the object graph, executes the command line and returns the
// process exit code. Errors are printed once, as "artio: <err>", through
// cli.FormatError.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, isTTY bool, getenv func(string) string) int {
	home := homeFromArgs(args, "")
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			_, _ = fmt.Fprintln(stderr, cli.FormatError(fmt.Errorf("find home directory: %w (use --home DIR)", err)))
			return 1
		}
		home = h
	}

	g := wire(home, getenv)
	application := g.app

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serve := func(ctx context.Context, r cli.ServeRequest) error {
		dist, err := fs.Sub(web.Dist, "dist")
		if err != nil {
			return fmt.Errorf("embedded web UI: %w", err)
		}
		return httpapi.Serve(ctx, application, httpapi.ServeOptions{
			Port: r.Port, NoOpen: r.NoOpen, Dev: r.Dev, DistFS: dist, Home: home, Out: stdout,
		})
	}

	root := cli.NewRootCmd(cli.Deps{
		App: application, Out: stdout, Err: stderr, In: stdin, IsTTY: isTTY, Serve: serve,
		SettingsErr: g.settingsErr,
	})
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintln(stderr, cli.FormatError(err))
		return cli.ExitCode(err)
	}
	return 0
}

// graph is the object graph run executes the command line against.
type graph struct {
	app         *app.App
	reg         *app.Registry
	settingsErr error // why the settings file failed to load; nil when it loaded
}

// wire builds the graph for home. A settings file that fails to load must
// not lock the user out of "artio config path" (or of fixing it), so the
// graph is still wired, from the defaults; the CLI then refuses every
// command that would act on the tools with those defaults (see
// cli.Deps.SettingsErr). Every saved settings change rebuilds the tool
// adapters, so a running server picks it up; only the port waits for the
// next "artio serve".
func wire(home string, getenv func(string) string) graph {
	configFile, cacheFile := jsonfile.DefaultPaths(getenv, home)
	settingsStore := jsonfile.NewSettingsStore(configFile)
	settings, settingsErr := settingsStore.Load(context.Background())
	if settingsErr != nil {
		settings = domain.DefaultSettings()
	}
	tools := newToolSet(home, getenv, filepath.Dir(cacheFile))
	reg := app.NewRegistry()
	reg.Replace(tools(settings))
	application := app.New(reg, settingsStore, jsonfile.NewUpdateCache(cacheFile), systemClock{})
	application.Settings.OnChange(func(st domain.Settings) { reg.Replace(tools(st)) })
	return graph{app: application, reg: reg, settingsErr: settingsErr}
}

// toolSet builds the registry's contents for st: the adapters of the tools
// st does not disable, with its per-tool overrides and command timeout, and
// the tools it disables.
type toolSet func(st domain.Settings) (adapters []port.ToolAdapter, disabled []domain.ToolID)

// newToolSet returns the toolSet for home. Every set shares one remote
// client, so its repository cache stays one cache.
func newToolSet(home string, getenv func(string) string, cacheDir string) toolSet {
	rem := &remote.Client{Runner: execx.OSRunner{}, CacheDir: filepath.Join(cacheDir, "repos")}
	constructors := map[domain.ToolID]func(shared.Options) port.ToolAdapter{
		domain.ClaudeCode: func(o shared.Options) port.ToolAdapter { return claudecode.New(o) },
		domain.Codex:      func(o shared.Options) port.ToolAdapter { return codex.New(o) },
		domain.OMP:        func(o shared.Options) port.ToolAdapter { return omp.New(o) },
		domain.OpenCode:   func(o shared.Options) port.ToolAdapter { return opencode.New(o) },
		domain.Pi:         func(o shared.Options) port.ToolAdapter { return pi.New(o) },
	}
	return func(st domain.Settings) ([]port.ToolAdapter, []domain.ToolID) {
		var adapters []port.ToolAdapter
		var disabled []domain.ToolID
		for _, id := range domain.AllToolIDs() {
			ov := st.Tools[id]
			if ov.Disabled {
				disabled = append(disabled, id)
				continue
			}
			adapters = append(adapters, constructors[id](shared.Options{
				Home:      home,
				ConfigDir: ov.ConfigDir,
				Binary:    ov.Binary,
				Getenv:    getenv,
				Runner:    execx.OSRunner{},
				Remote:    rem,
				Timeout:   time.Duration(st.CommandTimeout),
			}))
		}
		return adapters, disabled
	}
}

// homeFromArgs finds --home DIR or --home=DIR before cobra parses the line,
// because adapters need the home directory when they are constructed. The
// last occurrence wins; scanning stops at "--". It returns def when absent.
func homeFromArgs(args []string, def string) string {
	home := def
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return home
		case a == "--home":
			if i+1 < len(args) {
				home = args[i+1]
				i++
			}
		case strings.HasPrefix(a, "--home="):
			home = strings.TrimPrefix(a, "--home=")
		}
	}
	return home
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }
