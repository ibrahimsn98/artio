package app

import "github.com/ibrahimsn98/artio/internal/app/port"

// UpdateService checks for and reports available updates. Its methods are
// added together with the update checker.
type UpdateService struct {
	reg      *Registry
	settings port.SettingsStore
	cache    port.UpdateCache
	clock    port.Clock
}
