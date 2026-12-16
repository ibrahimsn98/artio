package app

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// SettingsService reads and changes artio's own settings.
type SettingsService struct {
	store port.SettingsStore
}

// Get returns the current settings.
func (s *SettingsService) Get(ctx context.Context) (domain.Settings, error) {
	return s.store.Load(ctx)
}

// Put validates and saves st.
func (s *SettingsService) Put(ctx context.Context, st domain.Settings) error {
	if err := st.Validate(); err != nil {
		return err
	}
	return s.store.Save(ctx, st)
}

// Path returns the settings file location.
func (s *SettingsService) Path() string { return s.store.Path() }

// Set changes one setting by key: port, update_stale_after, command_timeout,
// or tools.<id>.config_dir|binary|disabled.
func (s *SettingsService) Set(ctx context.Context, key, value string) error {
	st, err := s.store.Load(ctx)
	if err != nil {
		return err
	}
	// Copy the map so a failed Set never mutates what the store handed out.
	st.Tools = maps.Clone(st.Tools)
	if st.Tools == nil {
		st.Tools = map[domain.ToolID]domain.ToolOverride{}
	}
	if err := applySetting(&st, key, value); err != nil {
		return err
	}
	return s.Put(ctx, st)
}

func applySetting(st *domain.Settings, key, value string) error {
	switch key {
	case "port":
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("%w: port %q is not a number", domain.ErrInvalidArgument, value)
		}
		st.Port = n
		return nil
	case "update_stale_after":
		return st.UpdateStaleAfter.UnmarshalText([]byte(value))
	case "command_timeout":
		return st.CommandTimeout.UnmarshalText([]byte(value))
	}
	parts := strings.Split(key, ".")
	if len(parts) != 3 || parts[0] != "tools" {
		return fmt.Errorf("%w: unknown setting %q", domain.ErrInvalidArgument, key)
	}
	tool, err := domain.ParseToolID(parts[1])
	if err != nil {
		return err
	}
	o := st.Tools[tool]
	switch parts[2] {
	case "config_dir":
		o.ConfigDir = value
	case "binary":
		o.Binary = value
	case "disabled":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%w: %s %q is not a boolean", domain.ErrInvalidArgument, key, value)
		}
		o.Disabled = b
	default:
		return fmt.Errorf("%w: unknown setting %q", domain.ErrInvalidArgument, key)
	}
	st.Tools[tool] = o
	return nil
}
