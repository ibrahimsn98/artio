// Package sharedtest holds test helpers shared by the tool adapters' tests.
package sharedtest

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// AssertMaskedHidesSecrets checks servers, as an adapter read them, against
// what the API and `artio mcp list|show -o json` send with reveal off: the
// JSON of the masked DTOs.
//   - Every string in secrets appears in the JSON of the unmasked DTOs (the
//     fixture really holds it) and in none of the masked ones.
//   - Every string in visible (a value the adapter does not declare secret,
//     such as the name of an environment variable) is still shown masked.
//   - MergeSecrets restores each masked server to the one read, so a client
//     that sends a mask back keeps the stored value.
func AssertMaskedHidesSecrets(t testing.TB, servers []domain.MCPServer, secrets, visible []string) {
	t.Helper()
	plain, masked := make([]apidto.McpServer, len(servers)), make([]apidto.McpServer, len(servers))
	for i, s := range servers {
		plain[i] = apidto.MCPServerToDTO(s)
		masked[i] = apidto.MCPServerToDTO(s.Masked())
		if got := s.Masked().MergeSecrets(s); !reflect.DeepEqual(got, s) {
			t.Errorf("server %q: Masked then MergeSecrets = %#v, want %#v", s.Name, got, s)
		}
	}
	plainJSON, maskedJSON := encode(t, plain), encode(t, masked)
	for _, v := range secrets {
		if !strings.Contains(plainJSON, v) {
			t.Fatalf("the fixture lacks secret %q: %s", v, plainJSON)
		}
		if strings.Contains(maskedJSON, v) {
			t.Errorf("secret %q survives masking: %s", v, maskedJSON)
		}
	}
	for _, v := range visible {
		if !strings.Contains(maskedJSON, v) {
			t.Errorf("non-secret %q was masked: %s", v, maskedJSON)
		}
	}
}

func encode(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
