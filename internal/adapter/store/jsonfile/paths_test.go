package jsonfile

import "testing"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestDefaultPaths_XDG(t *testing.T) {
	cfg, cache := DefaultPaths(env(map[string]string{"XDG_CONFIG_HOME": "/x", "XDG_CACHE_HOME": "/y"}), "/home/u")
	if cfg != "/x/artio/config.json" || cache != "/y/artio/updates.json" {
		t.Fatalf("got %q %q", cfg, cache)
	}
}

func TestDefaultPaths_Fallback(t *testing.T) {
	cfg, cache := DefaultPaths(env(nil), "/home/u")
	if cfg != "/home/u/.config/artio/config.json" || cache != "/home/u/.cache/artio/updates.json" {
		t.Fatalf("got %q %q", cfg, cache)
	}
}

func TestDefaultPaths_RelativeXDGIgnored(t *testing.T) {
	cfg, cache := DefaultPaths(env(map[string]string{"XDG_CONFIG_HOME": "rel/cfg", "XDG_CACHE_HOME": "rel/cache"}), "/home/u")
	if cfg != "/home/u/.config/artio/config.json" || cache != "/home/u/.cache/artio/updates.json" {
		t.Fatalf("got %q %q", cfg, cache)
	}
}
