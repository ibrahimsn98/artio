package domain

// Scope is the configuration level a resource lives at.
type Scope string

// Known scopes.
const (
	ScopeUser    Scope = "user"
	ScopeProject Scope = "project"
)
