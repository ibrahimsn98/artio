package domain

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestDuration_JSONRoundTrip(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
		out  string
	}{
		{`"6h"`, 6 * time.Hour, `"6h"`},
		{`"90m"`, 90 * time.Minute, `"1h30m"`},
		{`"2m"`, 2 * time.Minute, `"2m"`},
		{`"15s"`, 15 * time.Second, `"15s"`},
		{`"1h0m30s"`, time.Hour + 30*time.Second, `"1h0m30s"`},
	}
	for _, tc := range tests {
		var d Duration
		if err := json.Unmarshal([]byte(tc.in), &d); err != nil {
			t.Fatal(err)
		}
		if time.Duration(d) != tc.want {
			t.Fatalf("%s: got %v", tc.in, time.Duration(d))
		}
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != tc.out {
			t.Fatalf("%s: marshal %s want %s", tc.in, b, tc.out)
		}
		var back Duration
		if err := json.Unmarshal(b, &back); err != nil || back != d {
			t.Fatalf("round trip: %v %v", back, err)
		}
	}
	var d Duration
	if err := json.Unmarshal([]byte(`"nope"`), &d); err == nil {
		t.Fatal("want error")
	}
}

func TestDefaultSettings(t *testing.T) {
	s := DefaultSettings()
	if s.Port != 7777 || s.UpdateStaleAfter != Duration(6*time.Hour) || s.CommandTimeout != Duration(2*time.Minute) || s.Tools == nil || len(s.Tools) != 0 {
		t.Fatalf("%+v", s)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSettings_Validate(t *testing.T) {
	mod := func(f func(*Settings)) Settings {
		s := DefaultSettings()
		f(&s)
		return s
	}
	tests := []struct {
		name string
		s    Settings
		ok   bool
	}{
		{"default", DefaultSettings(), true},
		{"port 0", mod(func(s *Settings) { s.Port = 0 }), false},
		{"port high", mod(func(s *Settings) { s.Port = 65536 }), false},
		{"port max", mod(func(s *Settings) { s.Port = 65535 }), true},
		{"stale 0", mod(func(s *Settings) { s.UpdateStaleAfter = 0 }), false},
		{"timeout neg", mod(func(s *Settings) { s.CommandTimeout = Duration(-time.Second) }), false},
		{"tool ok", mod(func(s *Settings) { s.Tools = map[ToolID]ToolOverride{ClaudeCode: {Binary: "/x"}} }), true},
		{"tool vim", mod(func(s *Settings) { s.Tools = map[ToolID]ToolOverride{"vim": {}} }), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.Validate()
			if tc.ok && err != nil {
				t.Fatal(err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("want ErrInvalidArgument, got %v", err)
			}
		})
	}
}

func TestUpdateReport_Stale(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		checked time.Time
		want    bool
	}{
		{"zero", time.Time{}, true},
		{"5h", now.Add(-5 * time.Hour), false},
		{"7h", now.Add(-7 * time.Hour), true},
	}
	for _, tc := range tests {
		r := UpdateReport{CheckedAt: tc.checked}
		if got := r.Stale(now, 6*time.Hour); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestUpdateReport_For(t *testing.T) {
	full := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	later := full.Add(time.Hour)
	r := UpdateReport{CheckedAt: full, Items: []UpdateStatus{
		{Tool: ClaudeCode, Ref: "a", CheckedAt: full},
		{Tool: Codex, Ref: "b", CheckedAt: later},
		{Tool: Codex, Ref: "c", CheckedAt: full},
		{Tool: OMP, Ref: "d"},
	}}
	for _, tc := range []struct {
		tool ToolID
		refs []string
		at   time.Time
	}{
		{Codex, []string{"b", "c"}, later}, // checked on its own since
		{ClaudeCode, []string{"a"}, full},
		{OMP, []string{"d"}, full}, // an item without a time
		{Pi, nil, full},
	} {
		got := r.For(tc.tool)
		var refs []string
		for _, it := range got.Items {
			refs = append(refs, it.Ref)
		}
		if !reflect.DeepEqual(refs, tc.refs) || !got.CheckedAt.Equal(tc.at) {
			t.Errorf("%s: items %v at %v, want %v at %v", tc.tool, refs, got.CheckedAt, tc.refs, tc.at)
		}
	}
	if len(r.Items) != 4 || !r.CheckedAt.Equal(full) {
		t.Fatal("receiver mutated")
	}
}

func TestUpdateReport_Replace(t *testing.T) {
	r := UpdateReport{Items: []UpdateStatus{
		{Tool: ClaudeCode, Ref: "a"},
		{Tool: Codex, Ref: "b"},
		{Tool: ClaudeCode, Ref: "c"},
	}}
	got := r.Replace(ClaudeCode, []UpdateStatus{{Tool: ClaudeCode, Ref: "d"}})
	if len(got.Items) != 2 || got.Items[0].Ref != "b" || got.Items[1].Ref != "d" {
		t.Fatalf("%+v", got.Items)
	}
	if len(r.Items) != 3 {
		t.Fatal("receiver mutated")
	}
	if got := r.Replace(Codex, nil); len(got.Items) != 2 {
		t.Fatalf("%+v", got.Items)
	}
}

func TestUpdateReport_Without(t *testing.T) {
	at := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	r := UpdateReport{CheckedAt: at, Items: []UpdateStatus{
		{Tool: ClaudeCode, Kind: KindPlugin, Ref: "a@m"},
		{Tool: Codex, Kind: KindPlugin, Ref: "a@m"},
		{Tool: ClaudeCode, Kind: KindSkill, Ref: "a@m"},
		{Tool: ClaudeCode, Kind: KindPlugin, Ref: "b@m"},
	}}
	got := r.Without(ClaudeCode, KindPlugin, "a@m")
	want := []UpdateStatus{r.Items[1], r.Items[2], r.Items[3]}
	if !reflect.DeepEqual(got.Items, want) || !got.CheckedAt.Equal(at) {
		t.Fatalf("got %+v", got)
	}
	if len(r.Items) != 4 {
		t.Fatal("receiver mutated")
	}
	if got := r.Without(Pi, KindPlugin, "a@m"); !reflect.DeepEqual(got.Items, r.Items) {
		t.Fatalf("nothing to drop: %+v", got.Items)
	}
}
