package domain

import "unicode/utf8"

// MaxOutputBytes is the number of trailing output bytes an OpResult keeps.
const MaxOutputBytes = 4096

// OpResult describes the outcome of a mutating operation.
type OpResult struct {
	// Commands are the tool commands run, with secrets omitted.
	Commands [][]string
	// Output keeps the last 4 KiB of command output; use TailOutput.
	Output string
	// File is the config file edited directly, if any.
	File string
	// RestartHint is true when the tool must be restarted to see the change.
	RestartHint bool
	// Notes tell the user what the tool did not say, such as a setting it
	// changed along the way. Each is one plain sentence or two.
	Notes []string
}

// TailOutput returns the last MaxOutputBytes of s, cut on a UTF-8 boundary.
func TailOutput(s string) string {
	if len(s) <= MaxOutputBytes {
		return s
	}
	s = s[len(s)-MaxOutputBytes:]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return s
}
