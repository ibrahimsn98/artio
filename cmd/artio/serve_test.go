//go:build !dev

package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestRun_ServeIsWired runs "artio serve --dev" through the composition
// root. A release build refuses --dev inside httpapi.Serve before it binds
// a port or mints a token, so this proves cli reaches httpapi without
// starting a server.
func TestRun_ServeIsWired(t *testing.T) {
	home := t.TempDir()
	var out, errb bytes.Buffer
	code := run([]string{"--home", home, "serve", "--dev", "--no-open", "--port", "17777"},
		strings.NewReader(""), &out, &errb, false, func(string) string { return "" })
	if code != 2 || !strings.Contains(errb.String(), "dev mode requires a dev build") {
		t.Fatalf("code %d err %q", code, errb.String())
	}
	if strings.Contains(out.String(), "artio UI:") {
		t.Fatalf("printed a URL: %q", out.String())
	}
}
