package shared

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/execx/execxtest"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

func TestLoadSkillLock_RealShape(t *testing.T) {
	home := copyHome(t)
	lock, err := LoadSkillLock(home)
	if err != nil {
		t.Fatal(err)
	}
	want := SkillLock{Skills: map[string]SkillLockEntry{
		"b": {
			Source: "owner/repo", SourceType: "github", SourceURL: "https://github.com/owner/repo.git",
			Commit: "1111111111111111111111111111111111111111", SkillPath: "skills/b/SKILL.md",
		},
	}}
	if !reflect.DeepEqual(lock, want) {
		t.Fatalf("lock = %+v, want %+v", lock, want)
	}
}

func TestLoadSkillLock_MissingIsEmpty(t *testing.T) {
	lock, err := LoadSkillLock(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(lock.Skills) != 0 {
		t.Fatalf("lock = %+v", lock)
	}
}

func TestLoadSkillLock_InvalidNamesFile(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, ".agents", ".skill-lock.json")
	writeFile(t, p, `{"version": 3, "skills": [`)
	_, err := LoadSkillLock(home)
	var pe *fsx.ParseError
	if !errors.As(err, &pe) || pe.Path != p {
		t.Fatalf("err = %v, want *fsx.ParseError naming %s", err, p)
	}
}

func TestAnnotateShared(t *testing.T) {
	home := copyHome(t)
	dir := filepath.Join(home, ".claude", "skills")
	agents := filepath.Join(home, ".agents", "skills")
	skills, err := ScanSkills(dir, ScanOptions{Origin: domain.OriginUser, SkipDot: true})
	if err != nil {
		t.Fatal(err)
	}
	lock, err := LoadSkillLock(home)
	if err != nil {
		t.Fatal(err)
	}
	// A link into ~/.agents/skills with no lock entry, and a link elsewhere.
	elsewhere := filepath.Join(home, "elsewhere", "e")
	writeFile(t, filepath.Join(elsewhere, "SKILL.md"), "")
	skills = append(skills,
		domain.Skill{Name: "orphan", Symlink: true, Target: filepath.Join(agents, "orphan"), Origin: domain.OriginUser},
		domain.Skill{Name: "e", Symlink: true, Target: elsewhere, Origin: domain.OriginUser},
		domain.Skill{Name: "sys", Symlink: true, Target: filepath.Join(agents, "b"), Origin: domain.OriginSystem, ReadOnly: true},
	)
	before := append([]domain.Skill(nil), skills...)

	got := AnnotateShared(skills, lock, agents)

	if !reflect.DeepEqual(skills, before) {
		t.Fatal("input slice modified")
	}
	byName := map[string]domain.Skill{}
	for _, s := range got {
		byName[s.Name] = s
	}
	if len(got) != len(skills) {
		t.Fatalf("got %d skills, want %d", len(got), len(skills))
	}
	if a := byName["a"]; a.Origin != domain.OriginUser || a.Source != nil {
		t.Fatalf("a = %+v, want untouched", a)
	}
	b := byName["b"]
	wantSrc := &domain.SkillSource{
		Repo: "owner/repo", URL: "https://github.com/owner/repo.git",
		Commit: "1111111111111111111111111111111111111111",
	}
	if b.Origin != domain.OriginShared || !reflect.DeepEqual(b.Source, wantSrc) {
		t.Fatalf("b = %+v (source %+v), want shared with %+v", b, b.Source, wantSrc)
	}
	if o := byName["orphan"]; o.Origin != domain.OriginShared || o.Source != nil {
		t.Fatalf("orphan = %+v, want shared without a source", o)
	}
	if e := byName["e"]; e.Origin != domain.OriginUser {
		t.Fatalf("e = %+v, want untouched", e)
	}
	if s := byName["sys"]; s.Origin != domain.OriginSystem {
		t.Fatalf("sys = %+v, want untouched", s)
	}
}

// TestAnnotateShared_ResolvesSymlinkedDirs covers a home reached through a
// symlink (macOS /var -> /private/var): the target and the agents dir are
// compared after resolving links.
func TestAnnotateShared_ResolvesSymlinkedDirs(t *testing.T) {
	home := copyHome(t)
	alias := filepath.Join(t.TempDir(), "home-alias")
	if err := os.Symlink(home, alias); err != nil {
		t.Fatal(err)
	}
	lock, err := LoadSkillLock(home)
	if err != nil {
		t.Fatal(err)
	}
	skills := []domain.Skill{{Name: "b", Symlink: true, Target: filepath.Join(home, ".agents", "skills", "b"), Origin: domain.OriginUser}}
	got := AnnotateShared(skills, lock, filepath.Join(alias, ".agents", "skills"))
	if got[0].Origin != domain.OriginShared || got[0].Source == nil {
		t.Fatalf("got %+v, want shared", got[0])
	}
}

func TestUpdateSharedSkill_Argv(t *testing.T) {
	fake := &execxtest.Fake{Responses: []execxtest.FakeResponse{{Result: execx.Result{Stdout: "Updated b\n"}}}}
	o := Options{
		Home:   "/home/u",
		Binary: "/opt/claude/bin/claude", // the tool's override must not be taken for npx
		Runner: fake,
		LookPath: func(name string) (string, error) {
			if name == "npx" {
				return "/usr/local/bin/npx", nil
			}
			return "", errors.New("not found")
		},
	}
	res, err := UpdateSharedSkill(context.Background(), o, "b")
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.CallLog()
	if len(calls) != 1 {
		t.Fatalf("calls = %+v", calls)
	}
	c := calls[0]
	wantArgs := []string{"--yes", "skills@1", "update", "-g", "b"}
	if c.Path != "/usr/local/bin/npx" || !slices.Equal(c.Args, wantArgs) || c.Dir != "/home/u" || c.Stdin != "" {
		t.Fatalf("call = %+v, want npx %v in /home/u", c, wantArgs)
	}
	if slices.Contains(c.Args, "-y") {
		t.Fatal("the skills CLI's -y must never be passed")
	}
	want := append([]string{"/usr/local/bin/npx"}, wantArgs...)
	if len(res.Commands) != 1 || !slices.Equal(res.Commands[0], want) || res.Output != "Updated b\n" {
		t.Fatalf("result = %+v", res)
	}
}

func TestUpdateSharedSkill_RejectsOptionLikeAndTraversal(t *testing.T) {
	fake := &execxtest.Fake{}
	o := Options{Runner: fake, LookPath: func(string) (string, error) { return "/usr/bin/npx", nil }}
	for _, name := range []string{"", "-g", "--yes", "-y", "../b", "a/b", ".hidden"} {
		if _, err := UpdateSharedSkill(context.Background(), o, name); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("UpdateSharedSkill(%q) err = %v, want ErrInvalidArgument", name, err)
		}
	}
	if n := len(fake.CallLog()); n != 0 {
		t.Fatalf("ran %d commands for invalid names", n)
	}
}

func TestUpdateSharedSkill_NoNpx(t *testing.T) {
	fake := &execxtest.Fake{}
	o := Options{Runner: fake, LookPath: func(string) (string, error) { return "", errors.New("not found") }}
	if _, err := UpdateSharedSkill(context.Background(), o, "b"); !errors.Is(err, domain.ErrBinaryNotFound) {
		t.Fatalf("err = %v, want ErrBinaryNotFound", err)
	}
	if n := len(fake.CallLog()); n != 0 {
		t.Fatalf("ran %d commands", n)
	}
}

func TestUpdateSharedSkill_CommandFailure(t *testing.T) {
	fake := &execxtest.Fake{Responses: []execxtest.FakeResponse{{
		Err: &execx.ExitError{Cmd: []string{"/usr/bin/npx", "--yes", "skills@1", "update", "-g", "b"}, ExitCode: 1, Stderr: "no such skill\n"},
	}}}
	o := Options{Runner: fake, LookPath: func(string) (string, error) { return "/usr/bin/npx", nil }}
	_, err := UpdateSharedSkill(context.Background(), o, "b")
	var ce *domain.CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 1 {
		t.Fatalf("err = %v, want *domain.CommandError", err)
	}
}
