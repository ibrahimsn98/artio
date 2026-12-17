package apptest

import (
	"context"
	"errors"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestFakeMCP_DeepCopies(t *testing.T) {
	ctx := context.Background()
	en := true
	in := domain.MCPServer{Name: "a", Env: map[string]string{"K": "v"}, Args: []string{"x"}, Enabled: &en}
	f := &FakeMCP{}
	if _, err := f.Add(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.Env["K"] = "mutated-input"
	got, _ := f.List(ctx)
	got[0].Env["K"] = "mutated-output"
	got[0].Args[0] = "y"
	*got[0].Enabled = false
	one, _ := f.Get(ctx, "a")
	if one.Env["K"] != "v" || one.Args[0] != "x" || !*one.Enabled {
		t.Fatalf("stored server changed: %+v", one)
	}
}

func TestFakes_UpdateMissingIsNotFound(t *testing.T) {
	ctx := context.Background()
	if _, err := (&FakeMarketplaces{}).Update(ctx, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("marketplaces: %v", err)
	}
	if _, err := (&FakePlugins{}).Update(ctx, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("plugins: %v", err)
	}
	if _, err := (&FakeSkills{}).Update(ctx, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("skills: %v", err)
	}
}

func TestFakeMCP_CallLogCopy(t *testing.T) {
	f := &FakeMCP{}
	_, _ = f.Remove(context.Background(), "z")
	l := f.CallLog()
	l[0] = "changed"
	if f.CallLog()[0] != "Remove z" {
		t.Fatal("CallLog shares storage")
	}
}
