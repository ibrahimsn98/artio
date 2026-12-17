package claudecode

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared/sharedtest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// TestClaude_MaskedDTOHidesSecrets pins C1: with reveal off no secret of a
// server reaches the API DTO, including an env or headers value of a shape
// that lands in Extra. Claude's "oauth" holds a client id and callback port
// only (the client secret is kept in the keychain), so it stays visible.
func TestClaude_MaskedDTOHidesSecrets(t *testing.T) {
	a, home, _ := newTestAdapter(t)
	list := func() []domain.MCPServer {
		got, err := a.MCP().List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	sharedtest.AssertMaskedHidesSecrets(t, list(), []string{"fixture-key", "fixture-token"}, []string{"plain-server", "alwaysLoad"})

	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {
  "odd": {"command": "c", "env": ["TOKEN=claude-env-1"], "headers": "Authorization: Bearer claude-hdr-2",
          "oauth": {"clientId": "claude-client-id", "callbackPort": 8080}}
}}`)
	got := list()
	if len(got) != 1 || got[0].Extra["env"] == nil || got[0].Extra["headers"] == nil {
		t.Fatalf("servers = %+v", got)
	}
	sharedtest.AssertMaskedHidesSecrets(t, got, []string{"claude-env-1", "claude-hdr-2"}, []string{"claude-client-id"})
}
