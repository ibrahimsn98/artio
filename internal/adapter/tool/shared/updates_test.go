package shared

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func sharedSkill(name, url, commit string) domain.Skill {
	return domain.Skill{
		Name: name, Origin: domain.OriginShared, Symlink: true,
		Source: &domain.SkillSource{Repo: "o/r", URL: url, Commit: commit},
	}
}

func TestCheckSharedSkills(t *testing.T) {
	const repo = "https://github.com/o/r.git"
	const other = "https://github.com/o/other.git"
	const broken = "https://github.com/o/broken.git"
	rem := &fakeRemote{
		shas: map[string]string{repo + "#HEAD": shaB, other + "#HEAD": shaA},
		errs: map[string]error{"ls " + broken + "#HEAD": errors.New("could not read from remote")},
	}
	skills := []domain.Skill{
		sharedSkill("s1", repo, shaA), // behind
		{Name: "mine", Origin: domain.OriginUser},
		sharedSkill("s2", repo, shaB),  // same repo, current
		sharedSkill("s3", other, shaA), // current
		sharedSkill("s4", broken, shaA),
		{Name: "s5", Origin: domain.OriginShared, Symlink: true}, // no lock entry
		{Name: "ps", Origin: domain.OriginPlugin, ReadOnly: true},
	}
	got := CheckSharedSkills(context.Background(), Options{Remote: rem}, skills, domain.ClaudeCode)

	item := func(ref, cur, latest string, st domain.UpdateState, errMsg string) domain.UpdateStatus {
		return domain.UpdateStatus{
			Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: ref,
			Current: cur, Latest: latest, State: st, Error: errMsg,
		}
	}
	want := []domain.UpdateStatus{
		item("s1", shaA, shaB, domain.StateAvailable, ""),
		item("s2", shaB, shaB, domain.StateUpToDate, ""),
		item("s3", shaA, shaA, domain.StateUpToDate, ""),
		item("s4", shaA, "", domain.StateUnknown, "could not read from remote"),
		item("s5", "", "", domain.StateUnknown, "no upstream recorded in the skill lock file"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
	calls := rem.callLog()
	slices.Sort(calls)
	wantCalls := []string{"ls " + broken + "#HEAD", "ls " + other + "#HEAD", "ls " + repo + "#HEAD"}
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("remote calls = %v, want one ls-remote per repo %v", calls, wantCalls)
	}
}

func TestCheckSharedSkills_NoRemote(t *testing.T) {
	got := CheckSharedSkills(context.Background(), Options{}, []domain.Skill{sharedSkill("s1", "https://x/r.git", shaA)}, domain.Codex)
	if len(got) != 1 || got[0].State != domain.StateUnknown || got[0].Error == "" || got[0].Tool != domain.Codex {
		t.Fatalf("got %+v", got)
	}
}

func TestCheckSharedSkills_NoCommitIsUnknown(t *testing.T) {
	rem := &fakeRemote{shas: map[string]string{"https://x/r.git#HEAD": shaA}}
	got := CheckSharedSkills(context.Background(), Options{Remote: rem}, []domain.Skill{sharedSkill("s1", "https://x/r.git", "")}, domain.Pi)
	if len(got) != 1 || got[0].State != domain.StateUnknown || got[0].Latest != shaA {
		t.Fatalf("got %+v", got)
	}
}
