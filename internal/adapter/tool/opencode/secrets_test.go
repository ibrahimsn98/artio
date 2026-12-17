package opencode

import (
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared/sharedtest"
)

// TestOpenCode_MaskedDTOHidesSecrets pins C1: with reveal off no secret of
// a server reaches the API DTO, including the oauth block in Extra and an
// environment, env or headers value of a shape that lands there.
func TestOpenCode_MaskedDTOHidesSecrets(t *testing.T) {
	a, _, _ := newTestAdapter(t, homeV1)
	sharedtest.AssertMaskedHidesSecrets(t, listMCP(t, a), []string{"fixture-key", "fixture-token"}, []string{"/srv"})

	b, home, _ := newTestAdapter(t, homeV2)
	sharedtest.AssertMaskedHidesSecrets(t, listMCP(t, b), []string{"fixture-pw", "fixture-search", "fixture-oc-oauth"}, []string{"30000"})

	writeFile(t, v2File(home), `{"plugins": [], "mcp": {"servers": {
  "odd": {"type": "remote", "url": "https://x", "oauth": {"clientId": "oc-id", "clientSecret": "oc-cs-1"},
          "headers": "Authorization: Bearer oc-hdr-2", "environment": ["K=oc-env-3"], "env": {"K": "oc-env-4"},
          "cwd": "/oc/dir"}
}}}`)
	sharedtest.AssertMaskedHidesSecrets(t, listMCP(t, b), []string{"oc-cs-1", "oc-hdr-2", "oc-env-3", "oc-env-4"}, []string{"/oc/dir"})
}
