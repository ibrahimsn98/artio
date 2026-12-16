package jsonfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestUpdateCache_MissingIsEmpty(t *testing.T) {
	got, err := NewUpdateCache(filepath.Join(t.TempDir(), "u.json")).Load(context.Background())
	if err != nil || !reflect.DeepEqual(got, domain.UpdateReport{}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestUpdateCache_RoundTrip(t *testing.T) {
	c := NewUpdateCache(filepath.Join(t.TempDir(), "sub", "u.json"))
	at := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	want := domain.UpdateReport{CheckedAt: at, Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "p@m", Current: "1.0.0", Latest: "1.1.0", State: domain.StateAvailable, CheckedAt: at},
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "s", State: domain.StateError, CheckedAt: at, Error: "boom"},
	}}
	if err := c.Save(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	got, err := c.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestUpdateCache_CorruptIsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "u.json")
	if err := os.WriteFile(path, []byte("{garbage"), 0o644); err != nil { //nolint:gosec // G306: test fixture
		t.Fatal(err)
	}
	got, err := NewUpdateCache(path).Load(context.Background())
	if err != nil || !reflect.DeepEqual(got, domain.UpdateReport{}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestUpdateCache_WrongVersionIsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "u.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"checked_at":"2026-12-16T10:00:00Z","items":[{"tool":"x"}]}`), 0o644); err != nil { //nolint:gosec // G306: test fixture
		t.Fatal(err)
	}
	got, err := NewUpdateCache(path).Load(context.Background())
	if err != nil || !reflect.DeepEqual(got, domain.UpdateReport{}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestUpdateCache_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := NewUpdateCache(filepath.Join(t.TempDir(), "u.json"))
	if _, err := c.Load(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("load err = %v", err)
	}
	if err := c.Save(ctx, domain.UpdateReport{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("save err = %v", err)
	}
}
