package cli

import (
	"bytes"
	"context"
	"testing"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

type harness struct {
	d        Deps
	out, err *bytes.Buffer
	settings *apptest.FakeSettingsStore
}

func newHarness(t *testing.T, tools ...domain.Tool) *harness {
	t.Helper()
	h := &harness{out: &bytes.Buffer{}, err: &bytes.Buffer{}}
	var adapters []*apptest.FakeAdapter
	for _, tl := range tools {
		adapters = append(adapters, &apptest.FakeAdapter{Tool: tl})
	}
	reg := app.NewRegistry(portAdapters(adapters)...)
	h.settings = &apptest.FakeSettingsStore{Settings: domain.DefaultSettings(), FilePath: "/cfg/artio/config.json"}
	h.d = Deps{
		App: app.New(reg, h.settings, &apptest.FakeUpdateCache{}, apptest.FixedClock{}),
		Out: h.out, Err: h.err, In: bytes.NewReader(nil),
	}
	return h
}

// run executes the root command with args and returns the error.
func (h *harness) run(args ...string) error {
	root := NewRootCmd(h.d)
	root.SetArgs(args)
	return root.ExecuteContext(context.Background())
}
