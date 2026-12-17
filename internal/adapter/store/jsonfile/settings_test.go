package jsonfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestSettingsStore_MissingReturnsDefaults(t *testing.T) {
	s := NewSettingsStore(filepath.Join(t.TempDir(), "config.json"))
	got, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, domain.DefaultSettings()) {
		t.Fatalf("got %+v", got)
	}
}

func TestSettingsStore_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	s := NewSettingsStore(path)
	want := domain.Settings{
		Port:             8080,
		UpdateStaleAfter: domain.Duration(3 * time.Hour),
		CommandTimeout:   domain.Duration(90 * time.Second),
		Tools: map[domain.ToolID]domain.ToolOverride{
			domain.ClaudeCode: {ConfigDir: "/c", Binary: "/b", Disabled: true},
		},
	}
	if err := s.Save(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	raw, _ := os.ReadFile(path) //nolint:gosec // G304: test temp path
	if !strings.HasSuffix(string(raw), "}\n") || !strings.Contains(string(raw), "\n  \"port\": 8080") ||
		!strings.Contains(string(raw), `"version": 1`) {
		t.Fatalf("unexpected format:\n%s", raw)
	}
}

func TestSettingsStore_InvalidJSONError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o644); err != nil { //nolint:gosec // G306: test fixture
		t.Fatal(err)
	}
	_, err := NewSettingsStore(path).Load(context.Background())
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("err = %v", err)
	}
}

func TestSettingsStore_PartialOverlaysDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"port": 8080, "future": true}`), 0o644); err != nil { //nolint:gosec // G306: test fixture
		t.Fatal(err)
	}
	got, err := NewSettingsStore(path).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := domain.DefaultSettings()
	want.Port = 8080
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestSettingsStore_LoadInvalidSettings(t *testing.T) {
	for name, body := range map[string]string{
		"port":     `{"port": 0}`,
		"tool":     `{"tools": {"bogus": {"disabled": true}}}`,
		"duration": `{"command_timeout": "-1s"}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil { //nolint:gosec // G306: test fixture
				t.Fatal(err)
			}
			_, err := NewSettingsStore(path).Load(context.Background())
			if err == nil || !strings.Contains(err.Error(), path) || !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestSettingsStore_SaveInvalidWritesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	path := filepath.Join(dir, "config.json")
	bad := domain.DefaultSettings()
	bad.Port = 0
	err := NewSettingsStore(path).Save(context.Background(), bad)
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("dir created: %v", statErr)
	}
}

func TestSettingsStore_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := NewSettingsStore(filepath.Join(t.TempDir(), "config.json"))
	if _, err := s.Load(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("load err = %v", err)
	}
	if err := s.Save(ctx, domain.DefaultSettings()); !errors.Is(err, context.Canceled) {
		t.Fatalf("save err = %v", err)
	}
}

func TestSettingsStore_Path(t *testing.T) {
	if got := NewSettingsStore("/p/config.json").Path(); got != "/p/config.json" {
		t.Fatalf("Path = %q", got)
	}
}
