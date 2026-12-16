// Package jsonfile persists artio's own settings and update cache as JSON files.
package jsonfile

import (
	"path/filepath"
)

// DefaultPaths returns the settings file and update-cache file locations.
// XDG_CONFIG_HOME and XDG_CACHE_HOME are honored only when absolute, as the
// XDG base directory spec requires relative values to be ignored.
func DefaultPaths(getenv func(string) string, home string) (configFile, cacheFile string) {
	configHome := absOr(getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config"))
	cacheHome := absOr(getenv("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	return filepath.Join(configHome, "artio", "config.json"), filepath.Join(cacheHome, "artio", "updates.json")
}

func absOr(v, fallback string) string {
	if filepath.IsAbs(v) {
		return v
	}
	return fallback
}
