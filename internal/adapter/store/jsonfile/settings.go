package jsonfile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

const fileVersion = 1

var _ port.SettingsStore = (*SettingsStore)(nil)

// SettingsStore persists domain.Settings as a JSON file.
type SettingsStore struct {
	path string
}

// NewSettingsStore returns a store backed by the file at path.
func NewSettingsStore(path string) *SettingsStore { return &SettingsStore{path: path} }

// Path returns the settings file location.
func (s *SettingsStore) Path() string { return s.path }

type settingsFile struct {
	Version          int                         `json:"version"`
	Port             *int                        `json:"port,omitempty"`
	UpdateStaleAfter *domain.Duration            `json:"update_stale_after,omitempty"`
	CommandTimeout   *domain.Duration            `json:"command_timeout,omitempty"`
	Tools            map[string]toolOverrideFile `json:"tools,omitempty"`
}

type toolOverrideFile struct {
	ConfigDir string `json:"config_dir,omitempty"`
	Binary    string `json:"binary,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
}

// Load reads the settings file, overlaying present fields on the defaults.
// A missing file yields the defaults.
func (s *SettingsStore) Load(ctx context.Context) (domain.Settings, error) {
	if err := ctx.Err(); err != nil {
		return domain.Settings{}, err
	}
	out := domain.DefaultSettings()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return domain.Settings{}, fmt.Errorf("read settings %s: %w", s.path, err)
	}
	var f settingsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return domain.Settings{}, fmt.Errorf("parse settings %s: %w", s.path, err)
	}
	if f.Port != nil {
		out.Port = *f.Port
	}
	if f.UpdateStaleAfter != nil {
		out.UpdateStaleAfter = *f.UpdateStaleAfter
	}
	if f.CommandTimeout != nil {
		out.CommandTimeout = *f.CommandTimeout
	}
	for id, t := range f.Tools {
		out.Tools[domain.ToolID(id)] = domain.ToolOverride{ConfigDir: t.ConfigDir, Binary: t.Binary, Disabled: t.Disabled}
	}
	if err := out.Validate(); err != nil {
		return domain.Settings{}, fmt.Errorf("invalid settings %s: %w", s.path, err)
	}
	return out, nil
}

// Save validates and writes the settings atomically.
func (s *SettingsStore) Save(ctx context.Context, v domain.Settings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := v.Validate(); err != nil {
		return err
	}
	f := settingsFile{
		Version:          fileVersion,
		Port:             &v.Port,
		UpdateStaleAfter: &v.UpdateStaleAfter,
		CommandTimeout:   &v.CommandTimeout,
	}
	if len(v.Tools) > 0 {
		f.Tools = make(map[string]toolOverrideFile, len(v.Tools))
		for id, t := range v.Tools {
			f.Tools[string(id)] = toolOverrideFile{ConfigDir: t.ConfigDir, Binary: t.Binary, Disabled: t.Disabled}
		}
	}
	return writeJSON(s.path, f)
}

func writeJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil { // Encode appends the trailing newline
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: user config dir, 0755 per spec
		return fmt.Errorf("create dir for %s: %w", path, err)
	}
	return fsx.WriteFileAtomic(path, buf.Bytes(), 0o644)
}
