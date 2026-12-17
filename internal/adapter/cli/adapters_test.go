package cli

import (
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/app/port"
)

func portAdapters(in []*apptest.FakeAdapter) []port.ToolAdapter {
	out := make([]port.ToolAdapter, 0, len(in))
	for _, a := range in {
		out = append(out, a)
	}
	return out
}
