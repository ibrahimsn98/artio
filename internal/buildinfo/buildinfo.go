// Package buildinfo holds version metadata injected at link time.
package buildinfo

import (
	"fmt"
	"runtime/debug"
)

// Set via -ldflags -X, all three or none.
var (
	Version string
	Commit  string
	Date    string
)

// String returns a one-line human-readable version.
func String() string {
	info, _ := debug.ReadBuildInfo()
	return describe(Version, Commit, Date, info)
}

// describe names the version set at link time, else the module version Go
// itself records, which is all `go install` leaves.
func describe(version, commit, date string, info *debug.BuildInfo) string {
	switch {
	case version != "":
		return fmt.Sprintf("artio %s (%s, %s)", version, commit, date)
	case info != nil && info.Main.Version != "" && info.Main.Version != "(devel)":
		return "artio " + info.Main.Version
	}
	return "artio dev"
}
