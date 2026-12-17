package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
)

// errAborted is returned when the user declines a confirmation. It exits 1
// and main prints "artio: aborted".
var errAborted = errors.New("aborted")

// confirmOrAbort is the one-liner destructive commands call: nil means
// proceed, errAborted means the user said no, ctx.Err() means Ctrl-C.
func confirmOrAbort(ctx context.Context, d Deps, yes bool, prompt string) error {
	ok, err := confirm(ctx, d, yes, prompt)
	if err != nil {
		return err
	}
	if !ok {
		return errAborted
	}
	return nil
}

// confirm asks the user to approve a destructive action. --yes approves
// without asking. Without a terminal and without --yes it fails rather than
// guessing, and so does an input that ends before an answer. Cancelling ctx
// (Ctrl-C) abandons the read at once and returns ctx.Err().
func confirm(ctx context.Context, d Deps, yes bool, prompt string) (bool, error) {
	if yes {
		return true, nil
	}
	if !d.IsTTY {
		return false, errNeedYes()
	}
	_, _ = fmt.Fprintf(d.Err, "%s [y/N]: ", prompt)

	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() { // abandoned (not leaked forever) when the process exits
		line, err := bufio.NewReader(d.In).ReadString('\n')
		ch <- result{line, err}
	}()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case r := <-ch:
		if r.err != nil && r.line == "" {
			return false, errNeedYes() // EOF is not a "no"
		}
		switch strings.ToLower(strings.TrimSpace(r.line)) {
		case "y", "yes":
			return true, nil
		}
		return false, nil
	}
}

func errNeedYes() error { return usageErr("use --yes to confirm in non-interactive mode") }
