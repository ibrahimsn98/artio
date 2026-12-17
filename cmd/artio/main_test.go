package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestHomeFromArgs(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{nil, "/default"},
		{[]string{"tools"}, "/default"},
		{[]string{"--home", "/a", "tools"}, "/a"},
		{[]string{"tools", "--home=/b"}, "/b"},
		{[]string{"--home"}, "/default"},
		{[]string{"--home", "/a", "--home=/c"}, "/c"},
		{[]string{"--", "--home", "/z"}, "/default"},
	}
	for _, tt := range tests {
		if got := homeFromArgs(tt.args, "/default"); got != tt.want {
			t.Errorf("%v = %q, want %q", tt.args, got, tt.want)
		}
	}
}

func TestBuildAdapters_SkipsDisabled(t *testing.T) {
	st := domain.DefaultSettings()
	st.Tools = map[domain.ToolID]domain.ToolOverride{
		domain.Codex: {Disabled: true},
		domain.Pi:    {ConfigDir: "/x"},
	}
	ids := map[domain.ToolID]bool{}
	for _, a := range buildAdapters(t.TempDir(), st, func(string) string { return "" }, t.TempDir()) {
		ids[a.ID()] = true
	}
	if ids[domain.Codex] || len(ids) != 4 || !ids[domain.Pi] {
		t.Fatalf("ids = %v", ids)
	}
}

func TestRun_ConfigPathWorksWithCorruptSettings(t *testing.T) {
	home := t.TempDir()
	var out, errb bytes.Buffer
	env := map[string]string{"XDG_CONFIG_HOME": home + "/cfg", "XDG_CACHE_HOME": home + "/cache"}
	write(t, home+"/cfg/artio/config.json", "{not json")
	code := run([]string{"--home", home, "config", "path"}, strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] })
	if code != 0 || strings.TrimSpace(out.String()) != home+"/cfg/artio/config.json" {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
	out.Reset()
	errb.Reset()
	code = run([]string{"--home", home, "config", "get"}, strings.NewReader(""), &out, &errb, false, func(k string) string { return env[k] })
	if code == 0 || !strings.HasPrefix(errb.String(), "artio: ") {
		t.Fatalf("config get on corrupt file: code %d err %q", code, errb.String())
	}
}

func TestRun_BadOutputExit2(t *testing.T) {
	home := t.TempDir()
	var out, errb bytes.Buffer
	code := run([]string{"--home", home, "-o", "yaml", "version"}, strings.NewReader(""), &out, &errb, false, func(string) string { return "" })
	if code != 2 || strings.Count(errb.String(), "artio: ") != 1 {
		t.Fatalf("code %d err %q", code, errb.String())
	}
}
