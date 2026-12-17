package cli

import (
	"github.com/spf13/cobra"

	"bytes"
	"context"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

type harness struct {
	d        Deps
	out, err *bytes.Buffer
	reg      *app.Registry
	settings *apptest.FakeSettingsStore
	cache    *apptest.FakeUpdateCache
}

func newHarness(t *testing.T, tools ...domain.Tool) *harness {
	t.Helper()
	var adapters []*apptest.FakeAdapter
	for _, tl := range tools {
		adapters = append(adapters, &apptest.FakeAdapter{Tool: tl})
	}
	return newHarnessFor(t, adapters...)
}

// newHarnessFor is newHarness for adapters the test has already equipped
// with fake ports.
func newHarnessFor(t *testing.T, adapters ...*apptest.FakeAdapter) *harness {
	t.Helper()
	h := &harness{out: &bytes.Buffer{}, err: &bytes.Buffer{}, cache: &apptest.FakeUpdateCache{}}
	reg := app.NewRegistry(portAdapters(adapters)...)
	h.reg = reg
	h.settings = &apptest.FakeSettingsStore{Settings: domain.DefaultSettings(), FilePath: "/cfg/artio/config.json"}
	h.d = Deps{
		App: app.New(reg, h.settings, h.cache, apptest.FixedClock{}),
		Out: h.out, Err: h.err, In: bytes.NewReader(nil),
	}
	return h
}

// setClock rebuilds h's app around a clock fixed at now.
func (h *harness) setClock(now time.Time) {
	h.d.App = app.New(h.reg, h.settings, h.cache, apptest.FixedClock{T: now})
}

// run executes the root command with args and returns the error.
func (h *harness) run(args ...string) error {
	root := NewRootCmd(h.d)
	root.SetArgs(args)
	return root.ExecuteContext(context.Background())
}

// allCaps marks every action of every resource as supported through a tool
// CLI, with a display command named after the action.
func allCaps(prefix string) domain.Capabilities {
	caps := domain.Capabilities{}
	for _, k := range []domain.ResourceKind{domain.KindMarketplace, domain.KindPlugin, domain.KindSkill, domain.KindMCP} {
		caps[k] = map[domain.Action]domain.Capability{}
		for _, a := range []domain.Action{domain.ActList, domain.ActView, domain.ActAdd, domain.ActEdit, domain.ActRemove, domain.ActEnable, domain.ActDisable, domain.ActUpdate} {
			caps[k][a] = domain.Capability{Supported: true, Via: domain.ViaCLI, Command: prefix + " " + string(k) + " " + string(a) + " -- <id>"}
		}
	}
	return caps
}

// detectedTool returns a detected tool whose capabilities all use CLI commands.
func detectedTool(id domain.ToolID) domain.Tool {
	return domain.Tool{ID: id, Name: id.DisplayName(), Detected: true, Capabilities: allCaps(string(id))}
}

// ttyHarness gives h an interactive terminal whose user types answer.
func (h *harness) ttyHarness(answer string) {
	h.d.IsTTY = true
	h.d.In = bytes.NewReader([]byte(answer))
}

// newTestCmd returns a root command with its flags parsed for -o format.
func newTestCmd(h *harness, format string) *cobra.Command {
	root := NewRootCmd(h.d)
	_ = root.ParseFlags([]string{"-o", format})
	return root
}
