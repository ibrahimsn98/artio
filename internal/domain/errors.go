// Package domain holds artio's pure domain types.
package domain

import "errors"

// ErrInvalidArgument marks input that fails validation.
var ErrInvalidArgument = errors.New("invalid argument")
