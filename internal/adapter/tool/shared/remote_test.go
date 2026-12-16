package shared_test

import (
	"github.com/ibrahimsn98/artio/internal/adapter/remote"
	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
)

// The remote client is what composition wires into Options.Remote.
var _ shared.Remote = (*remote.Client)(nil)
