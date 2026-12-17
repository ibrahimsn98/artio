package domain

import "time"

// Plugin is an installed plugin.
type Plugin struct {
	ID          string
	Name        string
	Marketplace string
	Version     string
	CommitSHA   string
	Source      string
	// Enabled is nil when the tool has no enabled state.
	Enabled     *bool
	InstalledAt time.Time
	UpdatedAt   time.Time
	Scope       Scope
	ReadOnly    bool
	// Remote marks a plugin the tool installs from the user's online
	// account (Codex's plugins from a ChatGPT account) rather than from a
	// marketplace it configures. It can only be uninstalled.
	Remote bool
}

// CatalogEntry is a plugin offered by a marketplace.
type CatalogEntry struct {
	Name        string
	Marketplace string
	Description string
	Version     string
	Category    string
	Installed   bool
}
