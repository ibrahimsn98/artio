package cli

import (
	"bufio"
	"fmt"
	"strings"
)

// confirm asks the user to approve a destructive action. --yes approves
// without asking. Without a terminal and without --yes it fails rather than
// guessing.
func confirm(d Deps, yes bool, prompt string) (bool, error) {
	if yes {
		return true, nil
	}
	if !d.IsTTY {
		return false, usageErr("use --yes to confirm in non-interactive mode")
	}
	_, _ = fmt.Fprintf(d.Err, "%s [y/N]: ", prompt)
	line, err := bufio.NewReader(d.In).ReadString('\n')
	if err != nil && line == "" {
		return false, nil // EOF or closed input is a "no"
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}
