package codex

import (
	"context"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared/sharedtest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// TestCodex_MaskedDTOHidesSecrets pins C1: with reveal off no secret of a
// server reaches the API DTO, including a literal bearer_token and an env
// or http_headers value of a shape that lands in Extra. The names of
// environment variables (env_vars, bearer_token_env_var, the values of
// env_http_headers) are not secrets and stay visible.
func TestCodex_MaskedDTOHidesSecrets(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	list := func() []domain.MCPServer {
		got, err := a.MCP().List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	sharedtest.AssertMaskedHidesSecrets(t, list(), []string{"fixture-token", "fixture-key"}, []string{"HOME_TOKEN", "DOCS_TOKEN"})

	writeFile(t, configFile(home), `[mcp_servers.odd]
url = "https://x"
bearer_token = "codex-bearer-1"
http_headers = "Authorization: Bearer codex-hdr-2"
bearer_token_env_var = "ODD_TOKEN"
env_http_headers = { "X-Key" = "ODD_KEY_VAR" }

[mcp_servers.odd2]
command = "c"
env = ["TOKEN=codex-env-3"]
env_vars = ["PASS_THROUGH"]
`)
	sharedtest.AssertMaskedHidesSecrets(t, list(),
		[]string{"codex-bearer-1", "codex-hdr-2", "codex-env-3"},
		[]string{"ODD_TOKEN", "ODD_KEY_VAR", "PASS_THROUGH"})
}
