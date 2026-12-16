// Package execxtest provides a fake execx.Runner for tests.
package execxtest

import (
	"context"
	"slices"
	"sync"

	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

var _ execx.Runner = (*Fake)(nil)

// Call records one invocation of the Fake.
type Call struct {
	Path  string
	Args  []string
	Stdin string
	Env   []string
	Dir   string
}

// FakeResponse is a canned reply for one Run call.
type FakeResponse struct {
	Result execx.Result
	Err    error
}

// Fake is a concurrency-safe execx.Runner that records calls and replays
// Responses in order. With none left it returns an empty Result.
type Fake struct {
	mu        sync.Mutex
	Calls     []Call
	Responses []FakeResponse
}

// Run records the call and pops the next response.
func (f *Fake) Run(_ context.Context, c execx.Cmd) (execx.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, Call{
		Path: c.Path, Args: slices.Clone(c.Args), Stdin: c.Stdin,
		Env: slices.Clone(c.Env), Dir: c.Dir,
	})
	if len(f.Responses) == 0 {
		return execx.Result{}, nil
	}
	r := f.Responses[0]
	f.Responses = f.Responses[1:]
	return r.Result, r.Err
}

// CallLog returns a copy of the recorded calls.
func (f *Fake) CallLog() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Calls)
}
