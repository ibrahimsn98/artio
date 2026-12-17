package pi

import (
	"context"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared/sharedtest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// TestPi_MaskedDTOHidesSecrets pins C1: with reveal off no secret of a
// server reaches the API DTO, including the auth and oauth blocks in Extra
// and an env or headers value of a shape that lands there.
func TestPi_MaskedDTOHidesSecrets(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	list := func() []domain.MCPServer {
		got, err := a.MCP().List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	sharedtest.AssertMaskedHidesSecrets(t, list(),
		[]string{"tok-secret-1", "hdr-secret-2", "pi-oauth-secret-3", "pi-auth-secret-4"},
		[]string{"/work/dir", "streamable-http"})

	writeFile(t, mcpFile(home), `{"mcpServers": {
  "o": {"url": "https://x", "oauth": {"clientSecret": "cs-123"}, "auth": "bearer-456"},
  "e": {"command": "c", "env": ["TOKEN=pi-env-7"], "headers": "Authorization: pi-hdr-8", "cwd": "/pi/dir"}
}}`)
	sharedtest.AssertMaskedHidesSecrets(t, list(), []string{"cs-123", "bearer-456", "pi-env-7", "pi-hdr-8"}, []string{"/pi/dir"})
}
