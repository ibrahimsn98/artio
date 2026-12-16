package claudecode

import (
	"context"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// Check is not implemented yet.
func (updatePort) Check(context.Context) ([]domain.UpdateStatus, error) {
	return nil, domain.ErrNotSupported
}
