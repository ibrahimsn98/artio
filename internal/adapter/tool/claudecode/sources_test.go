package claudecode

import (
	"context"
	"errors"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared/sharedtest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// TestClaude_MarketplaceAddSourceRules pins I2: Claude Code judges marketplace
// sources by the shared rules (ruling R31).
func TestClaude_MarketplaceAddSourceRules(t *testing.T) {
	for _, tc := range sharedtest.SourceCases() {
		t.Run(tc.Name, func(t *testing.T) {
			a, _, run := newTestAdapter(t)
			_, err := a.Marketplaces().Add(context.Background(), tc.Src)
			calls := run.CallLog()
			if !tc.OK {
				if !errors.Is(err, domain.ErrInvalidArgument) || len(calls) != 0 {
					t.Fatalf("err = %v, calls = %+v; want ErrInvalidArgument and no command", err, calls)
				}
				return
			}
			if err != nil || len(calls) != 1 {
				t.Fatalf("err = %v, calls = %+v", err, calls)
			}
			if args := calls[0].Args; args[len(args)-1] != tc.Src.Value {
				t.Fatalf("argv = %q, want the source last", args)
			}
		})
	}
}
