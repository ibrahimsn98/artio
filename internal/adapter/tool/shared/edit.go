package shared

import (
	"errors"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
	"github.com/ibrahimsn98/artio/internal/platform/tomledit"
)

// EditFile is fsx.EditFile for tool adapters: a file that changed during the
// edit gives an error matching both domain.ErrConflict and fsx.ErrConflict.
// Adapters call this, never fsx.EditFile directly.
func EditFile(path string, opts fsx.EditOptions, edit func(old []byte) ([]byte, error)) error {
	err := fsx.EditFile(path, opts, edit)
	if errors.Is(err, fsx.ErrConflict) {
		return fmt.Errorf("%w: %w", domain.ErrConflict, err)
	}
	return err
}

// EditJSON edits a JSON or JSONC file in place with jsonedit. A file that
// fails to parse, before or after fn, gives a *fsx.ParseError and nothing is
// written.
func EditJSON(path string, opts fsx.EditOptions, fn func(d *jsonedit.Doc) error) error {
	render := func(d *jsonedit.Doc) ([]byte, error) { return d.Bytes(), nil }
	return editParsed(path, opts, jsonedit.Parse, render, fn)
}

// EditTOML edits a TOML file in place with tomledit. A file that fails to
// parse, before or after fn, gives a *fsx.ParseError and nothing is written.
func EditTOML(path string, opts fsx.EditOptions, fn func(d *tomledit.Doc) error) error {
	render := func(d *tomledit.Doc) ([]byte, error) { return d.Bytes() }
	return editParsed(path, opts, tomledit.Parse, render, fn)
}

// editParsed parses the old bytes, applies fn, renders the result and parses
// that again with the same parser, so a document the parser rejects is never
// written (defense in depth against editor bugs).
func editParsed[D any](path string, opts fsx.EditOptions, parse func([]byte) (D, error),
	render func(D) ([]byte, error), fn func(D) error,
) error {
	return EditFile(path, opts, func(old []byte) ([]byte, error) {
		doc, err := parse(old)
		if err != nil {
			return nil, &fsx.ParseError{Path: path, Err: err}
		}
		if err := fn(doc); err != nil {
			return nil, err
		}
		out, err := render(doc)
		if err != nil {
			return nil, &fsx.ParseError{Path: path, Err: err}
		}
		if _, err := parse(out); err != nil {
			return nil, &fsx.ParseError{Path: path, Err: fmt.Errorf("edited document is invalid: %w", err)}
		}
		return out, nil
	})
}
