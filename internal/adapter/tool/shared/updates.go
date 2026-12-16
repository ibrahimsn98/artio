package shared

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// updateParallelism bounds concurrent remote calls within one check.
const updateParallelism = 4

var errNoRemote = errors.New("no remote client configured for update checks")

// gitRef is a remote ref to resolve with LsRemote.
type gitRef struct{ url, ref string }

// refResult is the outcome of one LsRemote.
type refResult struct {
	sha string
	err error
}

// lsRemoteAll resolves each distinct ref once, at most updateParallelism at
// a time.
func lsRemoteAll(ctx context.Context, r Remote, refs []gitRef) map[gitRef]refResult {
	out := make(map[gitRef]refResult, len(refs))
	var uniq []gitRef
	for _, k := range refs {
		if _, seen := out[k]; !seen {
			out[k] = refResult{}
			uniq = append(uniq, k)
		}
	}
	results := make([]refResult, len(uniq))
	var g errgroup.Group
	g.SetLimit(updateParallelism)
	for i, k := range uniq {
		g.Go(func() error {
			sha, err := r.LsRemote(ctx, k.url, k.ref)
			results[i] = refResult{sha: sha, err: err}
			return nil
		})
	}
	_ = g.Wait()
	for i, k := range uniq {
		out[k] = results[i]
	}
	return out
}

// sameCommit reports whether two commit ids name the same commit, allowing
// one to be an abbreviation (7+ hex digits) of the other.
func sameCommit(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return a == b || (len(a) >= 7 && strings.HasPrefix(b, a))
}

// commitState compares an installed commit with the upstream one.
func commitState(current, latest string) domain.UpdateState {
	switch {
	case current == "" || latest == "":
		return domain.StateUnknown
	case sameCommit(current, latest):
		return domain.StateUpToDate
	default:
		return domain.StateAvailable
	}
}

// CheckSharedSkills checks each domain.OriginShared skill by comparing the
// commit the skill lock records with the upstream HEAD (one LsRemote per
// repository). Other skills are skipped. A skill without a recorded
// upstream, or whose upstream cannot be reached, is StateUnknown with Error.
func CheckSharedSkills(ctx context.Context, o Options, skills []domain.Skill, tool domain.ToolID) []domain.UpdateStatus {
	var out []domain.UpdateStatus
	var pending []int // indexes into out awaiting their upstream head
	var refs []gitRef
	for _, s := range skills {
		if s.Origin != domain.OriginShared {
			continue
		}
		st := domain.UpdateStatus{Tool: tool, Kind: domain.KindSkill, Ref: s.Name, State: domain.StateUnknown}
		switch {
		case s.Source == nil || s.Source.URL == "":
			st.Error = "no upstream recorded in the skill lock file"
		case o.Remote == nil:
			st.Current, st.Error = s.Source.Commit, errNoRemote.Error()
		default:
			st.Current = s.Source.Commit
			pending = append(pending, len(out))
			refs = append(refs, gitRef{url: s.Source.URL, ref: "HEAD"})
		}
		out = append(out, st)
	}
	if len(refs) == 0 {
		return out
	}
	heads := lsRemoteAll(ctx, o.Remote, refs)
	for j, i := range pending {
		res := heads[refs[j]]
		if res.err != nil {
			out[i].Error = res.err.Error()
			continue
		}
		out[i].Latest = res.sha
		out[i].State = commitState(out[i].Current, res.sha)
	}
	return out
}
