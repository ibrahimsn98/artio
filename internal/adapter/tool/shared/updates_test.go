package shared

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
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
	if len(got) != 1 || got[0].State != domain.StateUnknown || got[0].Latest != shaA || got[0].Error != "no installed commit is recorded" {
		t.Fatalf("got %+v", got)
	}
}

const (
	shaC        = "cccccccccccccccccccccccccccccccccccccccc"
	manifestRel = ".claude-plugin/marketplace.json"
	m1URL       = "https://github.com/owner/m1.git"
)

// m1Manifest is the upstream manifest of marketplace m1 used by the
// CheckClaudeFormat tests.
const m1Manifest = `{
  "name": "m1",
  "plugins": [
    {"name": "new", "version": "1.3.0", "source": "./plugins/new"},
    {"name": "same", "version": "v1.3.0", "source": "./plugins/same"},
    {"name": "urlsrc", "version": null, "source": {"source": "url", "url": "https://example.com/urlsrc.git"}},
    {"name": "ghsrc", "source": {"source": "github", "repo": "o/ghsrc", "ref": "v1"}},
    {"name": "pinned", "version": "unknown", "source": {"source": "url", "url": "https://example.com/pinned.git", "sha": "aaaaaaa"}},
    {"name": "rel", "source": "./plugins/rel"},
    {"name": "lsfail", "source": {"source": "git", "url": "https://example.com/lsfail.git"}},
    {"name": "kept", "source": {"source": "url", "url": "https://example.com/kept.git", "sha": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}},
    {"name": "bumped", "source": {"source": "url", "url": "https://example.com/bumped.git"}},
    {"name": "sub", "source": {"source": "git-subdir", "url": "https://example.com/mono.git", "path": "plugins/sub", "ref": "main"}},
    {"name": "noversion", "source": {"source": "url", "url": "https://example.com/noversion.git"}},
    {"name": "still", "source": {"source": "url", "url": "https://example.com/still.git"}},
    {"name": "derived", "source": {"source": "url", "url": "https://example.com/derived.git"}},
    {"name": "nocommit", "source": {"source": "url", "url": "https://example.com/nocommit.git", "ref": "v2"}},
    {"name": "bare", "source": {"source": "url", "url": "https://example.com/bare.git"}},
    {"name": "broken", "source": {"source": "url", "url": "https://example.com/broken.git"}},
    {"name": "garbled", "source": {"source": "url", "url": "https://example.com/garbled.git"}},
    {"name": "gonepin", "source": {"source": "url", "url": "https://example.com/gonepin.git", "sha": "cccccccccccccccccccccccccccccccccccccccc"}}
  ]
}`

func plugin(id, version, commit string) domain.Plugin {
	name, mkt := SplitPluginID(id)
	return domain.Plugin{ID: id, Name: name, Marketplace: mkt, Version: version, CommitSHA: commit}
}

func localSHAs(shas map[string]string) func(string) (MarketplaceManifest, string, error) {
	return func(mkt string) (MarketplaceManifest, string, error) {
		return MarketplaceManifest{Name: mkt}, shas[mkt], nil
	}
}

// statusByRef indexes statuses by kind and ref, failing on duplicates.
func statusByRef(t *testing.T, items []domain.UpdateStatus) map[string]domain.UpdateStatus {
	t.Helper()
	out := map[string]domain.UpdateStatus{}
	for _, it := range items {
		key := string(it.Kind) + ":" + it.Ref
		if _, dup := out[key]; dup {
			t.Fatalf("duplicate status %s", key)
		}
		out[key] = it
	}
	return out
}

func m1Input(plugins ...domain.Plugin) ClaudeFormatInput {
	return ClaudeFormatInput{
		Tool:          domain.ClaudeCode,
		Marketplaces:  []domain.Marketplace{{Name: "m1", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1"}}},
		Plugins:       plugins,
		LocalManifest: localSHAs(map[string]string{"m1": shaA}),
	}
}

func m1Remote() *fakeRemote {
	return &fakeRemote{
		files: map[string]fakeFile{m1URL + "##" + manifestRel: {data: []byte(m1Manifest), sha: shaB}},
		shas: map[string]string{
			"https://example.com/urlsrc.git#":   shaB,
			"https://github.com/o/ghsrc.git#v1": shaC,
		},
		errs: map[string]error{"ls https://example.com/lsfail.git#": errors.New("repository not found")},
	}
}

func TestCheckClaudeFormat_SemverNewerAvailable(t *testing.T) {
	got := CheckClaudeFormat(context.Background(), Options{Remote: m1Remote()}, m1Input(plugin("new@m1", "1.2.0", shaA)))
	st := statusByRef(t, got)["plugin:new@m1"]
	want := domain.UpdateStatus{
		Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "new@m1",
		Current: "1.2.0", Latest: "1.3.0", State: domain.StateAvailable,
	}
	if st != want {
		t.Fatalf("status = %+v, want %+v", st, want)
	}
}

func TestCheckClaudeFormat_EqualUpToDate(t *testing.T) {
	got := CheckClaudeFormat(context.Background(), Options{Remote: m1Remote()}, m1Input(plugin("same@m1", "1.3.0", "")))
	st := statusByRef(t, got)["plugin:same@m1"]
	if st.State != domain.StateUpToDate || st.Current != "1.3.0" || st.Latest != "v1.3.0" || st.Error != "" {
		t.Fatalf("status = %+v, want up to date", st)
	}
}

func TestCheckClaudeFormat_UnknownVersionComparesCommit(t *testing.T) {
	rem := m1Remote()
	in := m1Input(
		plugin("urlsrc@m1", "unknown", shaA), // url source moved on: available
		plugin("ghsrc@m1", "", shaC),         // github source at the same commit
		plugin("pinned@m1", "0.0.0", shaA),   // pinned sha (abbreviated) wins, no ls-remote
		plugin("rel@m1", "unknown", shaA),    // relative source: nothing to compare
		plugin("nosha@m1", "unknown", ""),    // no commit recorded
	)
	in.Plugins[4].Name = "lsfail" // git source, but no CommitSHA: no ls-remote
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))

	check := func(ref, cur, latest string, state domain.UpdateState, errMsg string) {
		t.Helper()
		st := got["plugin:"+ref]
		if st.Current != cur || st.Latest != latest || st.State != state || st.Error != errMsg {
			t.Errorf("%s = %+v, want current %q latest %q state %s error %q", ref, st, cur, latest, state, errMsg)
		}
	}
	check("urlsrc@m1", shaA, shaB, domain.StateAvailable, "")
	check("ghsrc@m1", shaC, shaC, domain.StateUpToDate, "")
	check("pinned@m1", shaA, "aaaaaaa", domain.StateUpToDate, "")
	// Every unknown says why.
	check("rel@m1", "unknown", "", domain.StateUnknown, "marketplace entry is a local path; no upstream to compare")
	check("nosha@m1", "unknown", "", domain.StateUnknown, "no version to compare, and no installed commit is recorded")

	calls := rem.callLog()
	slices.Sort(calls)
	want := []string{
		"fetch " + m1URL + "##" + manifestRel,
		"ls https://example.com/urlsrc.git#",
		"ls https://github.com/o/ghsrc.git#v1",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("remote calls = %v, want %v", calls, want)
	}
}

// A plugin that declares a version is compared by the version its upstream
// plugin.json declares, as Claude Code does: a new commit that keeps the
// version is no update. The commit decides only when the version is derived
// from the installed commit, or the upstream declares none.
func TestCheckClaudeFormat_DeclaredVersionReadsUpstreamManifest(t *testing.T) {
	const pj = ".claude-plugin/plugin.json"
	manifest := func(body string) fakeFile { return fakeFile{data: []byte(body), sha: shaB} }
	rem := m1Remote()
	for _, u := range []string{"bumped", "noversion", "still", "derived", "broken", "garbled"} {
		rem.shas["https://example.com/"+u+".git#"] = shaB
	}
	rem.shas["https://example.com/mono.git#main"] = shaB
	rem.files["https://example.com/kept.git#"+shaB+"#"+pj] = manifest(`{"name": "kept", "version": "0.4.0"}`)
	rem.files["https://example.com/bumped.git##"+pj] = manifest(`{"name": "bumped", "version": "1.1.0"}`)
	rem.files["https://example.com/mono.git#main#plugins/sub/"+pj] = manifest(`{"name": "sub", "version": "2.0.0"}`)
	rem.files["https://example.com/nocommit.git#v2#"+pj] = manifest(`{"name": "nocommit", "version": "3.0.0"}`)
	rem.files["https://example.com/bare.git##"+pj] = manifest(`{"name": "bare"}`)
	rem.files["https://example.com/garbled.git##"+pj] = manifest(`{`)
	rem.files["https://example.com/noversion.git##"+pj] = fakeFile{sha: shaB, missing: true}
	rem.errs["fetch https://example.com/gonepin.git#"+shaC+"#"+pj] = fmt.Errorf("%w: ref %q", domain.ErrNotFound, shaC)
	rem.errs["fetch https://example.com/broken.git##"+pj] = errors.New("authentication failed")
	in := m1Input(
		plugin("kept@m1", "0.4.0", shaA),                    // pinned commit moved, same version
		plugin("bumped@m1", "1.0.0", shaA),                  // moved, and the version went up
		plugin("sub@m1", "2.0.0", shaA),                     // git-subdir: plugin.json under its path
		plugin("noversion@m1", "1.0.0", shaA),               // no plugin.json upstream: the commit decides
		plugin("gonepin@m1", "1.0.0", shaA),                 // the pinned commit cannot be fetched
		plugin("still@m1", "1.0.0", shaB),                   // same commit: no manifest read
		plugin("derived@m1", "aaaaaaaaaaaa-0123abcd", shaA), // version derived from the commit
		plugin("nocommit@m1", "3.0.0", ""),                  // no installed commit: read at the ref
		plugin("bare@m1", "1.0.0", ""),                      // neither side has anything to compare
		plugin("broken@m1", "1.0.0", shaA),
		plugin("garbled@m1", "1.0.0", shaA),
	)
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))

	check := func(ref, cur, latest string, state domain.UpdateState, errMsg string) {
		t.Helper()
		st := got["plugin:"+ref]
		if st.Current != cur || st.Latest != latest || st.State != state || st.Error != errMsg {
			t.Errorf("%s = %+v, want current %q latest %q state %s error %q", ref, st, cur, latest, state, errMsg)
		}
	}
	check("kept@m1", "0.4.0", "0.4.0", domain.StateUpToDate, "")
	check("bumped@m1", "1.0.0", "1.1.0", domain.StateAvailable, "")
	check("sub@m1", "2.0.0", "2.0.0", domain.StateUpToDate, "")
	check("noversion@m1", shaA, shaB, domain.StateAvailable, "")
	check("still@m1", shaB, shaB, domain.StateUpToDate, "")
	check("derived@m1", shaA, shaB, domain.StateAvailable, "")
	check("nocommit@m1", "3.0.0", "3.0.0", domain.StateUpToDate, "")
	check("bare@m1", "1.0.0", "", domain.StateUnknown,
		"the upstream plugin.json declares no version, and no installed commit is recorded")
	check("broken@m1", shaA, shaB, domain.StateUnknown, "read upstream plugin.json: authentication failed")
	check("gonepin@m1", shaA, shaC, domain.StateUnknown, `read upstream plugin.json: not found: ref "`+shaC+`"`)
	if st := got["plugin:garbled@m1"]; st.State != domain.StateUnknown || !strings.HasPrefix(st.Error, "read upstream plugin.json: ") {
		t.Errorf("garbled@m1 = %+v, want unknown with a parse error", st)
	}

	calls := rem.callLog()
	slices.Sort(calls)
	want := []string{
		"fetch https://example.com/bare.git##" + pj,
		"fetch https://example.com/broken.git##" + pj,
		"fetch https://example.com/bumped.git##" + pj,
		"fetch https://example.com/garbled.git##" + pj,
		"fetch https://example.com/gonepin.git#" + shaC + "#" + pj,
		"fetch https://example.com/kept.git#" + shaB + "#" + pj,
		"fetch https://example.com/mono.git#main#plugins/sub/" + pj,
		"fetch https://example.com/nocommit.git#v2#" + pj,
		"fetch https://example.com/noversion.git##" + pj,
		"fetch " + m1URL + "##" + manifestRel,
		"ls https://example.com/broken.git#",
		"ls https://example.com/bumped.git#",
		"ls https://example.com/derived.git#",
		"ls https://example.com/garbled.git#",
		"ls https://example.com/mono.git#main",
		"ls https://example.com/noversion.git#",
		"ls https://example.com/still.git#",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("remote calls =\n%v\nwant\n%v", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestCheckClaudeFormat_RemoteErrorIsUnknown(t *testing.T) {
	rem := m1Remote()
	rem.errs["fetch https://git.example.com/m2.git#stable#"+manifestRel] = errors.New("authentication failed")
	in := m1Input(
		plugin("new@m1", "1.2.0", ""),
		plugin("x@m2", "1.0.0", ""),
		plugin("lsfail@m1", "unknown", shaA),
		plugin("gone@m1", "1.0.0", ""),
		plugin("y@nomkt", "1.0.0", ""),
	)
	in.Marketplaces = append(in.Marketplaces, domain.Marketplace{
		Name: "m2", Source: domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://git.example.com/m2.git", Ref: "stable"},
	})
	in.LocalManifest = localSHAs(map[string]string{"m1": shaA, "m2": shaC})
	items := CheckClaudeFormat(context.Background(), Options{Remote: rem}, in)
	if len(items) != 7 {
		t.Fatalf("got %d items, want 2 marketplaces + 5 plugins: %+v", len(items), items)
	}
	got := statusByRef(t, items)

	unknownWith := func(key, msg string) {
		t.Helper()
		st := got[key]
		if st.State != domain.StateUnknown || !strings.Contains(st.Error, msg) {
			t.Errorf("%s = %+v, want unknown with error containing %q", key, st, msg)
		}
	}
	unknownWith("marketplace:m2", "authentication failed")
	if m2 := got["marketplace:m2"]; m2.Current != shaC {
		t.Errorf("m2 current = %q, want the local sha kept", m2.Current)
	}
	unknownWith("plugin:x@m2", `marketplace "m2": fetch marketplace manifest: authentication failed`)
	unknownWith("plugin:lsfail@m1", "repository not found")
	unknownWith("plugin:gone@m1", `not listed in marketplace "m1"`)
	unknownWith("plugin:y@nomkt", `marketplace "nomkt" is not registered`)
	if st := got["plugin:new@m1"]; st.State != domain.StateAvailable {
		t.Errorf("new@m1 = %+v, want available despite the other failures", st)
	}
	if st := got["marketplace:m1"]; st.State != domain.StateAvailable || st.Current != shaA || st.Latest != shaB {
		t.Errorf("m1 = %+v, want available %s -> %s", st, shaA, shaB)
	}
}

func TestCheckClaudeFormat_MarketplaceSources(t *testing.T) {
	const m3 = `{"name":"m3","plugins":[{"name":"@scope/z","version":"2.0.0","source":"./z"}]}`
	dir := t.TempDir()
	m4Path := filepath.Join(dir, manifestRel)
	writeFile(t, m4Path, `{"name":"m4","plugins":[]}`)
	m3Hash, m4Hash := sha256Hex([]byte(m3)), sha256Hex([]byte(`{"name":"m4","plugins":[]}`))

	rem := &fakeRemote{
		files: map[string]fakeFile{
			m1URL + "##" + manifestRel:                                  {data: []byte(m1Manifest), sha: shaB},
			"git@example.com:o/m5.git#main#" + manifestRel:              {data: []byte(`{"name":"m5"}`), sha: shaC},
			"https://github.com/owner/m6.git#v2#" + manifestRel:         {data: []byte(`{"name":"m6"}`), sha: shaB},
			"https://github.com/owner/m7.git##" + manifestRel:           {data: []byte(`{"name":"m7"}`), sha: shaA},
			"https://github.com/owner/badjson.git##" + manifestRel:      {data: []byte(`{"name":`), sha: shaA},
			"https://github.com/owner/localerr.git##" + manifestRel:     {data: []byte(`{"name":"le"}`), sha: shaA},
			"https://github.com/owner/filehash.git##" + manifestRel:     {data: []byte(`{"name":"fh"}`), sha: shaA},
			"https://github.com/owner/filehash-old.git##" + manifestRel: {data: []byte(`{"name":"fh2"}`), sha: shaA},
		},
		http: map[string][]byte{"https://example.com/m3.json": []byte(m3)},
	}
	src := func(typ domain.SourceType, v, ref string) domain.MarketplaceSource {
		return domain.MarketplaceSource{Type: typ, Value: v, Ref: ref}
	}
	in := ClaudeFormatInput{
		Tool: domain.OMP,
		Marketplaces: []domain.Marketplace{
			{Name: "m1", Source: src(domain.SourceGitHub, "owner/m1", "")},
			{Name: "m3", Source: src(domain.SourceURL, "https://example.com/m3.json", "")},
			{Name: "m4", Source: src(domain.SourceLocal, dir, "")},
			{Name: "m4file", Source: src(domain.SourceLocal, m4Path, "")},
			{Name: "m5", Source: src(domain.SourceGit, "git@example.com:o/m5.git", "main")},
			{Name: "m6", Source: src(domain.SourceGitHub, "owner/m6", "v2")},
			{Name: "m7", Source: src(domain.SourceGitHub, "owner/m7", "")},
			{Name: "badjson", Source: src(domain.SourceGitHub, "owner/badjson", "")},
			{Name: "localerr", Source: src(domain.SourceGitHub, "owner/localerr", "")},
			{Name: "nosrc"},
			{Name: "relative", Source: src(domain.SourceLocal, "relative/dir", "")},
			{Name: "filehash", Source: src(domain.SourceGitHub, "owner/filehash", "")},
			{Name: "filehash-old", Source: src(domain.SourceGitHub, "owner/filehash-old", "")},
		},
		Plugins: []domain.Plugin{{ID: "@scope/z@m3", Version: "2.0.0"}},
		LocalManifest: func(mkt string) (MarketplaceManifest, string, error) {
			switch mkt {
			case "m1":
				return MarketplaceManifest{}, shaA, nil
			case "m3":
				return MarketplaceManifest{}, m3Hash, nil
			case "m4", "m4file":
				return MarketplaceManifest{}, m4Hash, nil
			case "m5":
				return MarketplaceManifest{}, shaC[:12], nil
			case "m6":
				return MarketplaceManifest{}, shaA, nil
			case "localerr":
				return MarketplaceManifest{}, "", errors.New("rev-parse failed")
			case "filehash": // OMP-style local hash of the catalog file
				return MarketplaceManifest{}, sha256Hex([]byte(`{"name":"fh"}`)), nil
			case "filehash-old":
				return MarketplaceManifest{}, sha256Hex([]byte(`{"name":"older"}`)), nil
			}
			return MarketplaceManifest{}, "", nil
		},
	}
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))

	check := func(name, cur, latest string, state domain.UpdateState, errPart string) {
		t.Helper()
		st := got["marketplace:"+name]
		if st.Tool != domain.OMP || st.Current != cur || st.Latest != latest || st.State != state ||
			(errPart == "") != (st.Error == "") || !strings.Contains(st.Error, errPart) {
			t.Errorf("%s = %+v, want current %q latest %q state %s error ~%q", name, st, cur, latest, state, errPart)
		}
	}
	check("m1", shaA, shaB, domain.StateAvailable, "")
	check("m3", m3Hash, m3Hash, domain.StateUpToDate, "")
	check("m4", m4Hash, m4Hash, domain.StateUpToDate, "")
	check("m4file", m4Hash, m4Hash, domain.StateUpToDate, "")
	check("m5", shaC[:12], shaC, domain.StateUpToDate, "")
	check("m6", shaA, shaB, domain.StateAvailable, "")
	check("m7", "", shaA, domain.StateUnknown, "no local revision to compare")
	check("badjson", "", "", domain.StateUnknown, "parse marketplace manifest")
	check("localerr", "", shaA, domain.StateUnknown, "rev-parse failed")
	check("nosrc", "", "", domain.StateUnknown, "unsupported marketplace source")
	check("relative", "", "", domain.StateUnknown, "is not absolute")
	check("filehash", sha256Hex([]byte(`{"name":"fh"}`)), sha256Hex([]byte(`{"name":"fh"}`)), domain.StateUpToDate, "")
	check("filehash-old", sha256Hex([]byte(`{"name":"older"}`)), sha256Hex([]byte(`{"name":"fh2"}`)), domain.StateAvailable, "")

	if st := got["plugin:@scope/z@m3"]; st.State != domain.StateUpToDate || st.Latest != "2.0.0" {
		t.Errorf("@scope/z@m3 = %+v, want up to date from the HTTP manifest", st)
	}
}

func TestCheckClaudeFormat_NoRemote(t *testing.T) {
	got := CheckClaudeFormat(context.Background(), Options{}, m1Input(plugin("new@m1", "1.2.0", "")))
	for _, st := range got {
		if st.State != domain.StateUnknown || st.Error == "" {
			t.Fatalf("status = %+v, want unknown with an error", st)
		}
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestDeclaredVersion(t *testing.T) {
	for _, tc := range []struct{ version, commit, want string }{
		{" 1.0.4 ", shaA, "1.0.4"},
		{"1.0.0-beta.1", shaA, "1.0.0-beta.1"},
		{"2.0.0", "", "2.0.0"},
		{"", shaA, ""},
		{"unknown", shaA, ""},
		{"0.0.0", "", ""},
		{"aaaaaaaaaaaa", shaA, ""},          // Claude Code's version from a commit
		{"AAAAAAAAAAAA-f37d92d1", shaA, ""}, // ... from a git-subdir commit
		{"aaaaaaaaaaaa", shaB, "aaaaaaaaaaaa"},
		{"aaaaaaaaaaaa", "", "aaaaaaaaaaaa"},
		{"20240101", shaA, "20240101"},
	} {
		if got := declaredVersion(plugin("p@m", tc.version, tc.commit)); got != tc.want {
			t.Errorf("declaredVersion(%q, %q) = %q, want %q", tc.version, tc.commit, got, tc.want)
		}
	}
}

// A pinned commit that moved settles nothing for a plugin that declares a
// version: without a remote to read its plugin.json, it stays unknown.
func TestCheckClaudeFormat_NoRemoteKeepsMovedPinUnknown(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, manifestRel), m1Manifest)
	in := ClaudeFormatInput{
		Tool:         domain.ClaudeCode,
		Marketplaces: []domain.Marketplace{{Name: "m1", Source: domain.MarketplaceSource{Type: domain.SourceLocal, Value: dir}}},
		Plugins:      []domain.Plugin{plugin("kept@m1", "0.4.0", shaA), plugin("pinned@m1", "0.0.0", shaA)},
	}
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{}, in))
	if st := got["plugin:kept@m1"]; st.State != domain.StateUnknown || st.Error != errNoRemote.Error() {
		t.Errorf("kept@m1 = %+v, want unknown with %q", st, errNoRemote)
	}
	if st := got["plugin:pinned@m1"]; st.State != domain.StateUpToDate {
		t.Errorf("pinned@m1 = %+v, want up to date by its pinned commit, without a remote", st)
	}
}

func TestCheckClaudeFormat_Order(t *testing.T) {
	in := m1Input(plugin("same@m1", "1.3.0", ""), plugin("new@m1", "1.2.0", ""))
	got := CheckClaudeFormat(context.Background(), Options{Remote: m1Remote()}, in)
	var refs []string
	for _, st := range got {
		refs = append(refs, string(st.Kind)+":"+st.Ref)
	}
	want := []string{"marketplace:m1", "plugin:same@m1", "plugin:new@m1"}
	if !slices.Equal(refs, want) {
		t.Fatalf("order = %v, want %v", refs, want)
	}
}

// Every plugin that ends up unknown without a failed source says why, in
// words: the version comparison that failed and, when no commit comparison
// could follow, why not.
func TestCheckClaudeFormat_UnknownReasons(t *testing.T) {
	const manifest = `{"name": "m1", "plugins": [
		{"name": "nover", "source": "./nover"},
		{"name": "mixed", "version": "a1b2c3d", "source": "./mixed"},
		{"name": "npmsrc", "version": "2.0.0", "source": {"source": "npm", "package": "npmsrc"}},
		{"name": "dirsrc", "source": {"source": "directory", "path": "/x"}},
		{"name": "bad", "source": 42},
		{"name": "norepo", "source": {"source": "git"}}
	]}`
	rem := &fakeRemote{files: map[string]fakeFile{m1URL + "##" + manifestRel: {data: []byte(manifest), sha: shaB}}}
	in := m1Input(
		plugin("nover@m1", "1.0.0", ""),
		plugin("mixed@m1", "1.0.0", ""),
		plugin("npmsrc@m1", "unknown", shaA),
		plugin("dirsrc@m1", "1.0.0", shaA),
		plugin("bad@m1", "1.0.0", shaA),
		plugin("norepo@m1", "1.0.0", shaA),
	)
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))
	want := map[string]string{
		"nover@m1":  "the marketplace lists no version, and no installed commit is recorded",
		"mixed@m1":  `versions "1.0.0" and "a1b2c3d" cannot be compared, and no installed commit is recorded`,
		"npmsrc@m1": `marketplace entry is a "npm" source; no upstream to compare`,
		"dirsrc@m1": "marketplace entry is a local path; no upstream to compare",
		"bad@m1":    "marketplace entry has no usable source; no upstream to compare",
		"norepo@m1": "marketplace entry names no repository; no upstream to compare",
	}
	for ref, msg := range want {
		if st := got["plugin:"+ref]; st.State != domain.StateUnknown || st.Error != msg {
			t.Errorf("%s = %+v, want unknown with error %q", ref, st, msg)
		}
	}
}
