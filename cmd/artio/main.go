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
// process exit code. Errors are printed once, as "artio: <err>".
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, isTTY bool, getenv func(string) string) int {
	home := homeFromArgs(args, "")
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "artio: find home directory: %v (use --home DIR)\n", err)
			return 1
		}
		home = h
	}

	configFile, cacheFile := jsonfile.DefaultPaths(getenv, home)
	settingsStore := jsonfile.NewSettingsStore(configFile)

	// A settings file that fails to load must not lock the user out of
	// "artio config path" (or of fixing it), so the graph is still wired,
	// from the defaults; the CLI then refuses every command that would act
	// on the tools with those defaults (see cli.Deps.SettingsErr).
	settings, settingsErr := settingsStore.Load(context.Background())
	if settingsErr != nil {
		settings = domain.DefaultSettings()
	}

	reg := app.NewRegistry(buildAdapters(home, settings, getenv, filepath.Dir(cacheFile))...)
	reg.Disable(disabledTools(settings)...)
	application := app.New(reg, settingsStore, jsonfile.NewUpdateCache(cacheFile), systemClock{})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serve := func(ctx context.Context, r cli.ServeRequest) error {
		dist, err := fs.Sub(web.Dist, "dist")
		if err != nil {
			return fmt.Errorf("embedded web UI: %w", err)
		}
		return httpapi.Serve(ctx, application, httpapi.ServeOptions{
			Port: r.Port, NoOpen: r.NoOpen, Dev: r.Dev, DistFS: dist, Out: stdout,
		})
	}

	root := cli.NewRootCmd(cli.Deps{
		App: application, Out: stdout, Err: stderr, In: stdin, IsTTY: isTTY, Serve: serve,
		SettingsErr: settingsErr,
	})
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "artio: %v\n", err)
		return cli.ExitCode(err)
	}
	return 0
}

// buildAdapters constructs the tool adapters, applying the per-tool overrides
// and skipping tools the user disabled.
func buildAdapters(home string, st domain.Settings, getenv func(string) string, cacheDir string) []port.ToolAdapter {
	rem := &remote.Client{Runner: execx.OSRunner{}, CacheDir: filepath.Join(cacheDir, "repos")}
	timeout := time.Duration(st.CommandTimeout)

	constructors := map[domain.ToolID]func(shared.Options) port.ToolAdapter{
		domain.ClaudeCode: func(o shared.Options) port.ToolAdapter { return claudecode.New(o) },
		domain.Codex:      func(o shared.Options) port.ToolAdapter { return codex.New(o) },
		domain.OMP:        func(o shared.Options) port.ToolAdapter { return omp.New(o) },
		domain.OpenCode:   func(o shared.Options) port.ToolAdapter { return opencode.New(o) },
		domain.Pi:         func(o shared.Options) port.ToolAdapter { return pi.New(o) },
	}
	var out []port.ToolAdapter
	for _, id := range domain.AllToolIDs() {
		ov := st.Tools[id]
		if ov.Disabled {
			continue
		}
		out = append(out, constructors[id](shared.Options{
			Home:      home,
			ConfigDir: ov.ConfigDir,
			Binary:    ov.Binary,
			Getenv:    getenv,
			Runner:    execx.OSRunner{},
			Remote:    rem,
			Timeout:   timeout,
		}))
	}
	return out
}

// disabledTools lists the tools st turns off, which buildAdapters skips.
func disabledTools(st domain.Settings) []domain.ToolID {
	var out []domain.ToolID
	for _, id := range domain.AllToolIDs() {
		if st.Tools[id].Disabled {
			out = append(out, id)
		}
	}
	return out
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
