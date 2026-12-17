package omp

import (
	"context"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared/sharedtest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// TestOMP_MaskedDTOHidesSecrets pins C1: with reveal off no secret of a
// server reaches the API DTO, including an env or headers value of a shape
// that lands in Extra and the auth and oauth blocks OMP declares secret.
func TestOMP_MaskedDTOHidesSecrets(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	list := func() []domain.MCPServer {
		got, err := a.MCP().List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	sharedtest.AssertMaskedHidesSecrets(t, list(), []string{"fixture-key", "fixture-token"}, []string{"alwaysLoad"})

	writeFile(t, mcpFile(home), `{"mcpServers": {
  "odd": {"url": "https://x", "headers": "Authorization: Bearer omp-hdr-1", "env": ["K=omp-env-2"],
          "auth": {"token": "omp-auth-3"}, "oauth": {"clientSecret": "omp-oauth-4"}, "cwd": "/omp/dir"}
}}`)
	sharedtest.AssertMaskedHidesSecrets(t, list(), []string{"omp-hdr-1", "omp-env-2", "omp-auth-3", "omp-oauth-4"}, []string{"/omp/dir"})
}
