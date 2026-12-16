// Package buildinfo holds version metadata injected at link time.
package buildinfo

import "fmt"

// Set via -ldflags -X.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// String returns a one-line human-readable version.
func String() string {
	return fmt.Sprintf("artio %s (%s, %s)", Version, Commit, Date)
}
