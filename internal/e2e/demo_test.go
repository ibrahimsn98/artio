package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDemoHome is a contributor helper, not a test. With ARTIO_DEMO_HOME=<dir>
// it assembles the e2e fixture home and fakebin under <dir>, so the web UI can
// be served (and screenshotted) without reading any real tool configuration.
// Run it through `make demo-home DIR=<abs dir>`.
func TestDemoHome(t *testing.T) {
	dir := os.Getenv("ARTIO_DEMO_HOME")
	if dir == "" {
		t.Skip("set ARTIO_DEMO_HOME=<dir> to assemble a demo home")
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("ARTIO_DEMO_HOME must be an absolute path, got %q", dir)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	e := newEnvAt(t, dir)
	t.Logf("demo home ready: %s", e.home)
}
