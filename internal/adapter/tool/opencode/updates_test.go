package opencode

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

const (
	shaA      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	skillsURL = "https://github.com/owner/skills.git"
)

func statuses(t *testing.T, a *Adapter) []domain.UpdateStatus {
	t.Helper()
	got, err := a.Updates().Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func pluginStatuses(t *testing.T, a *Adapter) []domain.UpdateStatus {
	t.Helper()
	var out []domain.UpdateStatus
	for _, s := range statuses(t, a) {
		if s.Kind == domain.KindPlugin {
			out = append(out, s)
		}
	}
	return out
}

// A plugin pinned to an exact version is compared with npm's latest; an
// unpinned one is unknown (OpenCode updates it when it starts) and is not
// looked up; local plugins are not checked; shared skills are compared by
// commit.
func TestOpenCode_UpdatesCheck(t *testing.T) {
	a, _, rem, run := remoteAdapter(t, homeV1, map[string]string{"@scope/bar": "1.3.0"}, map[string]string{skillsURL + "#HEAD": shaB})
	want := []domain.UpdateStatus{
		{
			Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "opencode-foo", State: domain.StateUnknown,
			Error: "not pinned to a version; OpenCode updates it when it starts",
		},
		{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "@scope/bar@1.2.0", Current: "1.2.0", Latest: "1.3.0", State: domain.StateAvailable},
		{Tool: domain.OpenCode, Kind: domain.KindSkill, Ref: "shared1", Current: shaA, Latest: shaB, State: domain.StateAvailable},
	}
	if got := statuses(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	if want := []string{"ls " + skillsURL + "#HEAD", "npm @scope/bar"}; !slices.Equal(rem.callLog(), want) {
		t.Fatalf("remote calls = %q, want %q", rem.callLog(), want)
	}
	if calls := run.CallLog(); len(calls) != 0 {
		t.Fatalf("ran %+v; an update check never runs opencode", calls)
	}
}

// V2: object entries are checked by their package; an unreachable registry
// makes that plugin unknown, with the error; local and filter entries are
// skipped.
func TestOpenCode_UpdatesCheck_V2(t *testing.T) {
	a, _, rem, _ := remoteAdapter(t, homeV2, map[string]string{"opencode-wakatime": "2.0.1"}, nil)
	want := []domain.UpdateStatus{
		{
			Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "opencode-acme-plugin", State: domain.StateUnknown,
			Error: "not pinned to a version; OpenCode updates it when it starts",
		},
		{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "opencode-wakatime@2.0.1", Current: "2.0.1", Latest: "2.0.1", State: domain.StateUpToDate},
		{
			Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "@acme/opencode-plugin@1.0.0", Current: "1.0.0",
			State: domain.StateUnknown, Error: errUnreachable.Error(),
		},
	}
	if got := statuses(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	if want := []string{"npm @acme/opencode-plugin", "npm opencode-wakatime"}; !slices.Equal(rem.callLog(), want) {
		t.Fatalf("remote calls = %q, want %q", rem.callLog(), want)
	}
}

// A range or tag pin is unknown and not looked up; a stable pin is not
// offered a pre-release, a pre-release pin is offered the final release;
// a plugin listed twice is checked once.
func TestOpenCode_UpdatesCheck_Pins(t *testing.T) {
	a, home, rem, _ := remoteAdapter(t, homeV1, map[string]string{"c": "1.3.0-rc.1", "d": "2.0.0", "e": "0.9.0"}, nil)
	writeFile(t, v1File(home), `{"plugin": ["a@^1.2.0", "b@latest", "c@1.2.0", "d@2.0.0-beta.1", "c@1.2.0", "e@1.0.0", ["f@1.0.0", {}]]}`)
	want := []domain.UpdateStatus{
		{
			Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "a@^1.2.0", Current: "^1.2.0", State: domain.StateUnknown,
			Error: `pinned to "^1.2.0", not an exact version; OpenCode updates it when it starts`,
		},
		{
			Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "b@latest", Current: "latest", State: domain.StateUnknown,
			Error: `pinned to "latest", not an exact version; OpenCode updates it when it starts`,
		},
		{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "c@1.2.0", Current: "1.2.0", Latest: "1.3.0-rc.1", State: domain.StateUpToDate},
		{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "d@2.0.0-beta.1", Current: "2.0.0-beta.1", Latest: "2.0.0", State: domain.StateAvailable},
		{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: "e@1.0.0", Current: "1.0.0", Latest: "0.9.0", State: domain.StateUpToDate},
	}
	if got := pluginStatuses(t, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	var npm []string
	for _, c := range rem.callLog() {
		if strings.HasPrefix(c, "npm ") {
			npm = append(npm, c)
		}
	}
	if want := []string{"npm c", "npm d", "npm e"}; !slices.Equal(npm, want) {
		t.Fatalf("npm calls = %q, want %q", npm, want)
	}
}

func TestOpenCode_UpdatesCheck_NoRemote(t *testing.T) {
	a := New(testOptions(t, copyHome(t, homeV1), &execxtest.Fake{}))
	got := statuses(t, a)
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	if s := got[1]; s.Ref != "@scope/bar@1.2.0" || s.State != domain.StateUnknown || !strings.Contains(s.Error, "no remote client") {
		t.Fatalf("plugin = %+v, want unknown naming the missing remote client", s)
	}
	if s := got[0]; s.Error != "not pinned to a version; OpenCode updates it when it starts" {
		t.Fatalf("unpinned plugin = %+v, want why it is unknown", s)
	}
	if s := got[2]; s.Ref != "shared1" || s.State != domain.StateUnknown || !strings.Contains(s.Error, "no remote client") {
		t.Fatalf("skill = %+v", s)
	}
}

func TestOpenCode_UpdatesCheck_Files(t *testing.T) {
	a, home, _, _ := remoteAdapter(t, homeV1, nil, nil)
	writeFile(t, v1File(home), `{ broken`)
	var pe *fsx.ParseError
	if _, err := a.Updates().Check(context.Background()); !errors.As(err, &pe) || pe.Path != v1File(home) {
		t.Fatalf("err = %v, want a ParseError naming the file", err)
	}

	// No config file: only the shared skills are checked.
	a = New(testOptions(t, t.TempDir(), &execxtest.Fake{}))
	if got := statuses(t, a); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestVersionState(t *testing.T) {
	for _, tt := range []struct {
		current, latest string
		want            domain.UpdateState
	}{
		{"1.2.0", "1.3.0", domain.StateAvailable},
		{"1.2.0", "1.2.0", domain.StateUpToDate},
		{"1.2.0", "1.1.9", domain.StateUpToDate},
		{"v1.2.0", "1.10.0", domain.StateAvailable},
		{"1.2.0", "1.3.0-rc.1", domain.StateUpToDate},
		{"1.3.0-rc.1", "1.3.0-rc.2", domain.StateAvailable},
		{"1.3.0-rc.1", "1.3.0", domain.StateAvailable},
		{"1.2.0", "", domain.StateUnknown},
		{"1.2.0", "0.0.0", domain.StateUnknown},
		{"1.2.0", "unknown", domain.StateUnknown},
		{"1.2.0", "a1b2c3d", domain.StateUnknown},
		{"^1.2.0", "1.3.0", domain.StateUnknown},
	} {
		if got := shared.SemverState(tt.current, tt.latest); got != tt.want {
			t.Errorf("versionState(%q, %q) = %s, want %s", tt.current, tt.latest, got, tt.want)
		}
	}
}

func TestExactPin(t *testing.T) {
	for pin, want := range map[string]bool{
		"1.2.0": true, "v1.2.0": true, "1.2.0-beta.1": true, "1.2.0+build.5": true,
		"": false, "1.2": false, "^1.2.0": false, "~1.2.0": false, "latest": false, "1.x": false, ">=1.0.0": false,
	} {
		if got := shared.ExactPin(pin); got != want {
			t.Errorf("exactPin(%q) = %t, want %t", pin, got, want)
		}
	}
}

// A latest version npm reports that cannot be ordered with the pin leaves
// the plugin unknown, saying so.
func TestOpenCode_UpdatesCheck_LatestNotSemver(t *testing.T) {
	a, home, _, _ := remoteAdapter(t, homeV1, map[string]string{"c": "nightly"}, nil)
	writeFile(t, v1File(home), `{"plugin": ["c@1.2.0"]}`)
	got := pluginStatuses(t, a)
	want := `npm's latest version "nightly" cannot be compared with "1.2.0"`
	if len(got) != 1 || got[0].State != domain.StateUnknown || got[0].Error != want {
		t.Fatalf("got %+v, want unknown with %q", got, want)
	}
}
