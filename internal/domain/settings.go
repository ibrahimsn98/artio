package domain

import (
	"fmt"
	"strings"
	"time"
)

// Default settings values.
const (
	DefaultPort             = 7777
	DefaultUpdateStaleAfter = 6 * time.Hour
	DefaultCommandTimeout   = 2 * time.Minute
)

// Duration is a time.Duration that marshals as a string such as "6h".
type Duration time.Duration

// MarshalText formats d compactly, dropping zero trailing minute and second units.
func (d Duration) MarshalText() ([]byte, error) {
	s := time.Duration(d).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return []byte(s), nil
}

// UnmarshalText parses a time.ParseDuration string.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return fmt.Errorf("%w: duration %q: %w", ErrInvalidArgument, b, err)
	}
	*d = Duration(v)
	return nil
}

// ToolOverride is a per-tool user override.
type ToolOverride struct {
	ConfigDir string
	Binary    string
	Disabled  bool
}

// Settings is artio's own configuration.
type Settings struct {
	Port             int
	UpdateStaleAfter Duration
	CommandTimeout   Duration
	Tools            map[ToolID]ToolOverride
}

// DefaultSettings returns the built-in defaults.
func DefaultSettings() Settings {
	return Settings{
		Port:             DefaultPort,
		UpdateStaleAfter: Duration(DefaultUpdateStaleAfter),
		CommandTimeout:   Duration(DefaultCommandTimeout),
		Tools:            map[ToolID]ToolOverride{},
	}
}

// Validate checks ranges and tool keys.
func (s Settings) Validate() error {
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("%w: port %d out of range 1..65535", ErrInvalidArgument, s.Port)
	}
	if s.UpdateStaleAfter <= 0 {
		return fmt.Errorf("%w: update stale-after must be positive", ErrInvalidArgument)
	}
	if s.CommandTimeout <= 0 {
		return fmt.Errorf("%w: command timeout must be positive", ErrInvalidArgument)
	}
	for id := range s.Tools {
		if _, err := ParseToolID(string(id)); err != nil {
			return fmt.Errorf("%w: unknown tool %q in settings", ErrInvalidArgument, id)
		}
	}
	return nil
}
