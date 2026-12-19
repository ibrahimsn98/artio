package shared

import (
	"context"
	"errors"
	"fmt"
	"path"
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
	name, mkt := domain.SplitPluginID(id)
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
		plugin("rel@m1", "unknown", shaA),    // kept in m1's repository, no version there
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
	check("rel@m1", "unknown", "", domain.StateUnknown, "neither plugin.json nor the marketplace entry declares a version")
	check("nosha@m1", "unknown", "", domain.StateUnknown, "no version to compare, and no installed commit is recorded")

	calls := rem.callLog()
	slices.Sort(calls)
	want := []string{
		"fetch " + m1URL + "##" + manifestRel,
		"fetchfiles " + m1URL + "#" + shaB + "#plugins/rel/.claude-plugin/plugin.json",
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
		"fetch https://example.com/mono.git#main#plugins/sub/" + pj + " in plugins/sub",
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
	m3Hash, m4Hash := CatalogDigest([]byte(m3)), CatalogDigest([]byte(`{"name":"m4","plugins":[]}`))
	// m3 as a server may send it: re-formatted, with a final newline.
	const m3Served = "{\n  \"plugins\": [{\"source\": \"./z\", \"version\": \"2.0.0\", \"name\": \"@scope/z\"}],\n  \"name\": \"m3\"\n}\n"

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
		http: map[string][]byte{"https://example.com/m3.json": []byte(m3), "https://example.com/m3fmt.json": []byte(m3Served)},
	}
	src := func(typ domain.SourceType, v, ref string) domain.MarketplaceSource {
		return domain.MarketplaceSource{Type: typ, Value: v, Ref: ref}
	}
	in := ClaudeFormatInput{
		Tool: domain.OMP,
		Marketplaces: []domain.Marketplace{
			{Name: "m1", Source: src(domain.SourceGitHub, "owner/m1", "")},
			{Name: "m3", Source: src(domain.SourceURL, "https://example.com/m3.json", "")},
			{Name: "m3fmt", Source: src(domain.SourceURL, "https://example.com/m3fmt.json", "")},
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
			case "m3", "m3fmt":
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
				return MarketplaceManifest{}, CatalogDigest([]byte(`{"name":"fh"}`)), nil
			case "filehash-old":
				return MarketplaceManifest{}, CatalogDigest([]byte(`{"name":"older"}`)), nil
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
	// The same catalog data, written differently: still up to date.
	check("m3fmt", m3Hash, m3Hash, domain.StateUpToDate, "")
	check("m4", m4Hash, m4Hash, domain.StateUpToDate, "")
	check("m4file", m4Hash, m4Hash, domain.StateUpToDate, "")
	check("m5", shaC[:12], shaC, domain.StateUpToDate, "")
	check("m6", shaA, shaB, domain.StateAvailable, "")
	check("m7", "", shaA, domain.StateUnknown, "no local revision to compare")
	check("badjson", "", "", domain.StateUnknown, "parse marketplace manifest")
	check("localerr", "", shaA, domain.StateUnknown, "rev-parse failed")
	check("nosrc", "", "", domain.StateUnknown, "unsupported marketplace source")
	check("relative", "", "", domain.StateUnknown, "is not absolute")
	check("filehash", CatalogDigest([]byte(`{"name":"fh"}`)), CatalogDigest([]byte(`{"name":"fh"}`)), domain.StateUpToDate, "")
	check("filehash-old", CatalogDigest([]byte(`{"name":"older"}`)), CatalogDigest([]byte(`{"name":"fh2"}`)), domain.StateAvailable, "")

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
		{"name": "nover", "source": {"source": "npm", "package": "nover"}},
		{"name": "mixed", "version": "a1b2c3d", "source": {"source": "npm", "package": "mixed"}},
		{"name": "npmsrc", "version": "2.0.0", "source": {"source": "npm", "package": "npmsrc"}},
		{"name": "dirsrc", "source": {"source": "directory", "path": "/x"}},
		{"name": "bad", "source": 42},
		{"name": "norepo", "source": {"source": "git"}},
		{"name": "nullsrc", "source": null}
	]}`
	rem := &fakeRemote{files: map[string]fakeFile{m1URL + "##" + manifestRel: {data: []byte(manifest), sha: shaB}}}
	in := m1Input(
		plugin("nover@m1", "1.0.0", ""),
		plugin("mixed@m1", "1.0.0", ""),
		plugin("npmsrc@m1", "unknown", shaA),
		plugin("dirsrc@m1", "1.0.0", shaA),
		plugin("bad@m1", "1.0.0", shaA),
		plugin("norepo@m1", "1.0.0", shaA),
		plugin("nullsrc@m1", "1.0.0", shaA),
	)
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))
	want := map[string]string{
		"nover@m1":   "the marketplace lists no version, and no installed commit is recorded",
		"mixed@m1":   `versions "1.0.0" and "a1b2c3d" cannot be compared, and no installed commit is recorded`,
		"npmsrc@m1":  `marketplace entry is a "npm" source; no upstream to compare`,
		"dirsrc@m1":  "marketplace entry is a local path; no upstream to compare",
		"bad@m1":     "marketplace entry has no usable source; no upstream to compare",
		"norepo@m1":  "marketplace entry names no repository; no upstream to compare",
		"nullsrc@m1": "marketplace entry has no usable source; no upstream to compare",
	}
	for ref, msg := range want {
		if st := got["plugin:"+ref]; st.State != domain.StateUnknown || st.Error != msg {
			t.Errorf("%s = %+v, want unknown with error %q", ref, st, msg)
		}
	}
}

// A plugin kept in its marketplace's repository resolves from the
// marketplace root as Claude Code documents it: a source starting with "./"
// (or ".") from the root, a bare name under metadata.pluginRoot, and never
// through "..".
func TestInRepoManifestPath(t *testing.T) {
	cases := []struct{ root, source, want, err string }{
		{"", "./plugins/a", "plugins/a/.claude-plugin/plugin.json", ""},
		{"", ".", ".claude-plugin/plugin.json", ""},
		{"", "./", ".claude-plugin/plugin.json", ""},
		{"./plugins", "fmt", "plugins/fmt/.claude-plugin/plugin.json", ""},
		{"plugins/", "tools/fmt", "plugins/tools/fmt/.claude-plugin/plugin.json", ""},
		{"./plugins", "./fmt", "fmt/.claude-plugin/plugin.json", ""}, // pluginRoot is for bare names only
		{"", "fmt", "", `marketplace entry path "fmt" does not start with "./"`},
		{"", "", "", `marketplace entry path "" does not start with "./"`},
		{"./plugins", "", "", `marketplace entry path "" does not start with "./"`},
		{"", "./a/../../x", "", `marketplace entry path "./a/../../x" contains ".."`},
		{"", "./a/../b", "", `marketplace entry path "./a/../b" contains ".."`},
		{"../up", "fmt", "", `marketplace entry path "fmt" under pluginRoot "../up" contains ".."`},
		{"/abs", "fmt", "", `marketplace entry path "fmt" under pluginRoot "/abs" is not relative`},
		{"", "./-x", "", `marketplace entry path "./-x" is not a usable path`},
	}
	for _, c := range cases {
		got, err := inRepoManifestPath(c.root, c.source)
		if errMsg := fmt.Sprint(err); got != c.want || (c.err == "" && err != nil) || (c.err != "" && errMsg != c.err) {
			t.Errorf("inRepoManifestPath(%q, %q) = %q, %v; want %q, %q", c.root, c.source, got, err, c.want, c.err)
		}
	}
}

// inRepoManifest is marketplace m1 with plugins kept in its own repository,
// and pluginRootManifest a marketplace that sets metadata.pluginRoot.
const (
	inRepoManifest = `{"name": "m1", "plugins": [
		{"name": "newer", "version": "1.0.0", "source": "./plugins/newer"},
		{"name": "drift", "version": "2.0.0", "source": "./plugins/drift"},
		{"name": "entryonly", "version": "2.0.0", "source": "./plugins/entryonly"},
		{"name": "placeholder", "version": "3.0.0", "source": "./plugins/placeholder"},
		{"name": "none", "source": "./plugins/none"},
		{"name": "garbled", "source": "./plugins/garbled"},
		{"name": "root", "source": "./"},
		{"name": "escape", "source": "./plugins/../../outside"},
		{"name": "bare", "source": "bare"},
		{"name": "gh", "version": "1.0.0", "source": {"source": "github", "repo": "o/gh"}}
	]}`
	pluginRootManifest = `{"name": "m2", "metadata": {"pluginRoot": "./plugins"}, "plugins": [
		{"name": "fmt", "source": "fmt"},
		{"name": "dotted", "source": "./tools/dotted"}
	]}`
	m2URL = "https://github.com/owner/m2.git"
)

// A plugin kept in its marketplace's git repository is compared by the
// version Claude Code computes for it: its plugin.json there first, then the
// marketplace entry. All of a marketplace's plugin.json files are read in one
// FetchFiles call, at the commit its manifest was read from.
func TestCheckClaudeFormat_InRepoPluginsReadPluginJSON(t *testing.T) {
	pj := func(dir string) string { return path.Join(dir, ".claude-plugin/plugin.json") }
	at := func(url, sha, dir string) string { return url + "#" + sha + "#" + pj(dir) }
	rem := &fakeRemote{files: map[string]fakeFile{
		m1URL + "##" + manifestRel:             {data: []byte(inRepoManifest), sha: shaB},
		m2URL + "##" + manifestRel:             {data: []byte(pluginRootManifest), sha: shaC},
		at(m1URL, shaB, "plugins/newer"):       {data: []byte(`{"version": "1.1.0"}`)},
		at(m1URL, shaB, "plugins/drift"):       {data: []byte(`{"version": "1.0.0"}`)},
		at(m1URL, shaB, "plugins/placeholder"): {data: []byte(`{"version": "0.0.0"}`)},
		at(m1URL, shaB, "plugins/none"):        {data: []byte(`{"name": "none"}`)},
		at(m1URL, shaB, "plugins/garbled"):     {data: []byte(`{`)},
		at(m1URL, shaB, "."):                   {data: []byte(`{"version": "4.0.0"}`)},
		at(m2URL, shaC, "plugins/fmt"):         {data: []byte(`{"version": "1.2.0"}`)},
		at(m2URL, shaC, "tools/dotted"):        {data: []byte(`{"version": "1.0.0"}`)},
	}, shas: map[string]string{"https://github.com/o/gh.git#": shaA}}
	in := ClaudeFormatInput{
		Tool: domain.ClaudeCode,
		Marketplaces: []domain.Marketplace{
			{Name: "m1", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1"}},
			{Name: "m2", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m2"}},
		},
		Plugins: []domain.Plugin{
			plugin("newer@m1", "1.0.0", shaA),       // plugin.json moved on
			plugin("drift@m1", "1.0.0", shaA),       // plugin.json wins over the entry's 2.0.0
			plugin("entryonly@m1", "1.0.0", shaA),   // no plugin.json: the entry decides
			plugin("placeholder@m1", "3.0.0", shaA), // a placeholder in plugin.json declares nothing
			plugin("none@m1", "unknown", shaA),      // no version anywhere
			plugin("garbled@m1", "1.0.0", shaA),
			plugin("root@m1", "4.0.0", shaA), // the marketplace root is the plugin
			plugin("escape@m1", "1.0.0", shaA),
			plugin("bare@m1", "1.0.0", shaA),
			plugin("gh@m1", "1.0.0", shaA), // from another repository, at the installed commit
			plugin("fmt@m2", "1.0.0", shaA),
			plugin("dotted@m2", "1.0.0", shaA),
		},
		LocalManifest: localSHAs(map[string]string{"m1": shaB, "m2": shaC}),
	}
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))

	check := func(ref, cur, latest string, state domain.UpdateState, errMsg string) {
		t.Helper()
		st := got["plugin:"+ref]
		if st.Current != cur || st.Latest != latest || st.State != state || st.Error != errMsg {
			t.Errorf("%s = %+v, want current %q latest %q state %s error %q", ref, st, cur, latest, state, errMsg)
		}
	}
	check("newer@m1", "1.0.0", "1.1.0", domain.StateAvailable, "")
	check("drift@m1", "1.0.0", "1.0.0", domain.StateUpToDate, "")
	check("entryonly@m1", "1.0.0", "2.0.0", domain.StateAvailable, "")
	check("placeholder@m1", "3.0.0", "3.0.0", domain.StateUpToDate, "")
	check("none@m1", "unknown", "", domain.StateUnknown, "neither plugin.json nor the marketplace entry declares a version")
	check("garbled@m1", "1.0.0", "", domain.StateUnknown,
		"read plugins/garbled/.claude-plugin/plugin.json in the marketplace repository: unexpected end of JSON input")
	check("root@m1", "4.0.0", "4.0.0", domain.StateUpToDate, "")
	check("escape@m1", "1.0.0", "", domain.StateUnknown, `marketplace entry path "./plugins/../../outside" contains ".."`)
	check("bare@m1", "1.0.0", "", domain.StateUnknown, `marketplace entry path "bare" does not start with "./"`)
	check("gh@m1", "1.0.0", "1.0.0", domain.StateUpToDate, "")
	check("fmt@m2", "1.0.0", "1.2.0", domain.StateAvailable, "")
	check("dotted@m2", "1.0.0", "1.0.0", domain.StateUpToDate, "")

	calls := rem.callLog()
	slices.Sort(calls)
	want := []string{
		"fetch " + m1URL + "##" + manifestRel,
		"fetch " + m2URL + "##" + manifestRel,
		"fetchfiles " + m1URL + "#" + shaB + "#" + strings.Join([]string{
			pj("."), pj("plugins/drift"), pj("plugins/entryonly"), pj("plugins/garbled"),
			pj("plugins/newer"), pj("plugins/none"), pj("plugins/placeholder"),
		}, ","),
		"fetchfiles " + m2URL + "#" + shaC + "#" + pj("plugins/fmt") + "," + pj("tools/dotted"),
		"ls https://github.com/o/gh.git#",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("remote calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}

// A marketplace repository that cannot be read leaves its in-repo plugins
// unknown, saying why.
func TestCheckClaudeFormat_InRepoReadFails(t *testing.T) {
	const manifest = `{"name": "m1", "plugins": [{"name": "root", "version": "1.0.0", "source": "./"}]}`
	rem := &fakeRemote{
		files: map[string]fakeFile{m1URL + "##" + manifestRel: {data: []byte(manifest), sha: shaB}},
		errs:  map[string]error{"fetchfiles " + m1URL + "#" + shaB + "#.claude-plugin/plugin.json": errors.New("connection reset")},
	}
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, m1Input(plugin("root@m1", "1.0.0", shaA))))
	if st := got["plugin:root@m1"]; st.State != domain.StateUnknown || st.Error != "read plugin.json in the marketplace repository: connection reset" {
		t.Fatalf("root@m1 = %+v", st)
	}
}

// A url marketplace serves just its marketplace.json: Claude Code cannot
// install a relative entry from it, and there is no repository or folder to
// read the plugin's plugin.json from.
func TestCheckClaudeFormat_URLMarketplaceRelativeEntry(t *testing.T) {
	const manifest = `{"name": "m", "plugins": [{"name": "rel", "source": "./plugins/rel"}]}`
	rem := &fakeRemote{http: map[string][]byte{"https://example.com/m.json": []byte(manifest)}}
	in := ClaudeFormatInput{
		Tool: domain.ClaudeCode,
		Marketplaces: []domain.Marketplace{
			{Name: "byurl", Source: domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/m.json"}},
		},
		Plugins: []domain.Plugin{plugin("rel@byurl", "1.0.0", shaA)},
	}
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))
	if st := got["plugin:rel@byurl"]; st.State != domain.StateUnknown || st.Error != "marketplace entry is a local path; no upstream to compare" {
		t.Errorf("rel@byurl = %+v", st)
	}
	if calls := rem.callLog(); !slices.Equal(calls, []string{"get https://example.com/m.json"}) {
		t.Fatalf("remote calls = %v, want only the url marketplace's manifest", calls)
	}
}

func TestCatalogDigest(t *testing.T) {
	const compact = `{"name":"m","plugins":[{"name":"p","version":1.0}]}`
	same := []string{
		compact + "\n",
		"{\n  \"plugins\": [\n    {\"version\": 1, \"name\": \"p\"}\n  ],\n  \"name\": \"m\"\n}\n",
		`{"name":"m","plugins":[{"name":"p","version":1e0}]}`,
	}
	for _, s := range same {
		if CatalogDigest([]byte(s)) != CatalogDigest([]byte(compact)) {
			t.Errorf("CatalogDigest(%q) differs from the same data written compactly", s)
		}
	}
	differ := []string{
		`{"name":"n","plugins":[{"name":"p","version":1.0}]}`,
		`{"name":"m","plugins":[{"name":"p","version":"1.0"}]}`,
		`{"name":"m","plugins":[{"name":"p","version":1.0}],"x":null}`,
		`{"name":"m","plugins":[{"name":"p","version":1.0},{"name":"q"}]}`,
	}
	for _, s := range differ {
		if CatalogDigest([]byte(s)) == CatalogDigest([]byte(compact)) {
			t.Errorf("CatalogDigest(%q) equals a different catalog's", s)
		}
	}
	if a, b := CatalogDigest([]byte(`[1,2]`)), CatalogDigest([]byte(`[2,1]`)); a == b {
		t.Error("CatalogDigest ignores the order of array items")
	}
	// Bytes that are not one JSON value are hashed as they are.
	for _, s := range []string{`{"name":`, `{} {}`, ``} {
		if got, want := CatalogDigest([]byte(s)), sha256Hex([]byte(s)); got != want {
			t.Errorf("CatalogDigest(%q) = %s, want the plain hash %s", s, got, want)
		}
	}
}

// versionlessManifest lists plugins kept in m1's repository that declare no
// version, but for "versioned".
const versionlessManifest = `{"name": "m1", "plugins": [
  {"name": "same", "source": "./plugins/same"},
  {"name": "fmt", "source": "./plugins/fmt"},
  {"name": "marked", "source": "./plugins/marked"},
  {"name": "changed", "source": "./plugins/changed"},
  {"name": "extra", "source": "./plugins/extra"},
  {"name": "missing", "source": "./plugins/missing"},
  {"name": "link", "source": "./plugins/link"},
  {"name": "many", "source": "./plugins/many"},
  {"name": "shaver", "source": "./plugins/shaver"},
  {"name": "gone", "source": "./plugins/gone"},
  {"name": "noinstall", "source": "./plugins/noinstall"},
  {"name": "versioned", "source": "./plugins/versioned"},
  {"name": "moved", "source": "./plugins/moved"},
  {"name": "samecommit", "source": "./plugins/samecommit"},
  {"name": "movedsame", "source": "./plugins/movedsame"}
]}`

// versionlessFixture serves versionlessManifest's plugins upstream at shaB
// and installs local copies under a temporary directory.
func versionlessFixture(t *testing.T) (*fakeRemote, ClaudeFormatInput) {
	t.Helper()
	upstream := map[string]string{ // repository path: content
		"plugins/same/README.md":       "same\n",
		"plugins/fmt/.mcp.json":        `{"servers":{"a":1}}`,
		"plugins/changed/README.md":    "new\n",
		"plugins/missing/skills/x.md":  "x",
		"plugins/link/docs.md":         "", // symlinks upstream, below
		"plugins/link/conf.json":       `{"a": 1}`,
		"plugins/many/a.md":            "a",
		"plugins/many/b.md":            "b",
		"plugins/many/c.md":            "c",
		"plugins/many/d.md":            "d",
		"plugins/shaver/README.md":     "new\n",
		"plugins/versioned/README.md":  "v",
		"plugins/moved/README.md":      "new\n",
		"plugins/samecommit/README.md": "new\n",
		"plugins/movedsame/README.md":  "same\n",
	}
	names := []string{"same", "fmt", "marked", "changed", "extra", "missing", "link", "many", "shaver", "gone", "noinstall", "versioned", "moved", "samecommit", "movedsame"}
	for _, n := range names {
		upstream["plugins/"+n+"/.claude-plugin/plugin.json"] = `{"name": "` + n + `"}`
	}
	upstream["plugins/versioned/.claude-plugin/plugin.json"] = `{"version": "1.0.0"}`
	rem := &fakeRemote{files: map[string]fakeFile{m1URL + "##" + manifestRel: {data: []byte(versionlessManifest), sha: shaB}}}
	for p, body := range upstream {
		rem.files[m1URL+"#"+shaB+"#"+p] = fakeFile{data: []byte(body), link: strings.HasPrefix(p, "plugins/link/") && !strings.HasSuffix(p, "plugin.json")}
	}

	cache := t.TempDir()
	installs := map[string]string{}
	local := func(name string, files map[string]string) {
		dir := filepath.Join(cache, name)
		installs[name+"@m1"] = dir
		files[".claude-plugin/plugin.json"] = upstream["plugins/"+name+"/.claude-plugin/plugin.json"]
		for p, body := range files {
			writeFile(t, filepath.Join(dir, filepath.FromSlash(p)), body)
		}
	}
	local("same", map[string]string{"README.md": "same\n"})
	local("fmt", map[string]string{".mcp.json": "{\n  \"servers\": {\"a\": 1}\n}\n"})
	local("marked", map[string]string{".in_use/123": "pid", ".orphaned_at": "1765000000000"})
	local("changed", map[string]string{"README.md": "old\n"})
	local("extra", map[string]string{"notes.txt": "local"})
	local("missing", map[string]string{})
	// Regular files here; a symlinked JSON file is not read upstream.
	local("link", map[string]string{"docs.md": "docs", "conf.json": `{"a": 1}`})
	local("many", map[string]string{})
	local("shaver", map[string]string{"README.md": "old\n"})
	local("versioned", map[string]string{"README.md": "v"})
	local("moved", map[string]string{"README.md": "old\n"})
	local("samecommit", map[string]string{"README.md": "old\n"})
	local("movedsame", map[string]string{"README.md": "same\n"})
	installs["gone@m1"] = filepath.Join(cache, "gone")

	var plugins []domain.Plugin
	for _, n := range names {
		plugins = append(plugins, plugin(n+"@m1", "unknown", shaA))
	}
	plugins[slices.Index(names, "shaver")].Version = "0123456789ab"
	plugins[slices.Index(names, "versioned")].Version = "1.0.0"
	// Versions Claude Code derives from the installed commit when nothing
	// declares one: its first 12 hex digits.
	plugins[slices.Index(names, "moved")].Version = shaA[:12]
	plugins[slices.Index(names, "movedsame")].Version = shaA[:12]
	plugins[slices.Index(names, "samecommit")].Version = shaB[:12]
	plugins[slices.Index(names, "samecommit")].CommitSHA = shaB
	return rem, ClaudeFormatInput{
		Tool:          domain.ClaudeCode,
		Marketplaces:  []domain.Marketplace{{Name: "m1", Source: domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1"}}},
		Plugins:       plugins,
		LocalManifest: localSHAs(map[string]string{"m1": shaB}),
		InstallPath:   func(id string) string { return installs[id] },
	}
}

func TestCheckClaudeFormat_VersionlessInRepoByFiles(t *testing.T) {
	rem, in := versionlessFixture(t)
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))

	const reinstall = "; with no version to compare, an update does not replace it: reinstall the plugin"
	check := func(ref, cur, latest string, state domain.UpdateState, errPrefix string) {
		t.Helper()
		st := got["plugin:"+ref]
		if st.Current != cur || st.Latest != latest || st.State != state ||
			(errPrefix == "") != (st.Error == "") || !strings.HasPrefix(st.Error, errPrefix) {
			t.Errorf("%s = %+v, want current %q latest %q state %s error %q...", ref, st, cur, latest, state, errPrefix)
		}
	}
	// The same files as upstream: up to date.
	check("same@m1", "unknown", "unknown", domain.StateUpToDate, "")
	// JSON is compared by its data: Claude Code rewrites some files.
	check("fmt@m1", "unknown", "unknown", domain.StateUpToDate, "")
	// Claude Code's own markers are not the plugin's files.
	check("marked@m1", "unknown", "unknown", domain.StateUpToDate, "")
	check("changed@m1", "unknown", "", domain.StateUnknown, "installed copy differs from upstream: README.md"+reinstall)
	check("extra@m1", "unknown", "", domain.StateUnknown, "installed copy differs from upstream: notes.txt"+reinstall)
	check("missing@m1", "unknown", "", domain.StateUnknown, "installed copy differs from upstream: skills/x.md"+reinstall)
	check("link@m1", "unknown", "", domain.StateUnknown, "installed copy differs from upstream: conf.json, docs.md"+reinstall)
	check("many@m1", "unknown", "", domain.StateUnknown, "installed copy differs from upstream: a.md, b.md, c.md and 1 more"+reinstall)
	// A version is recorded: an update can tell, so no advice to reinstall.
	if st := got["plugin:shaver@m1"]; st.State != domain.StateUnknown || st.Error != "installed copy differs from upstream: README.md" {
		t.Errorf("shaver@m1 = %+v, want unknown naming README.md only", st)
	}
	check("gone@m1", "unknown", "", domain.StateUnknown, "read the installed copy: ")
	check("noinstall@m1", "unknown", "", domain.StateUnknown, "neither plugin.json nor the marketplace entry declares a version")
	check("versioned@m1", "1.0.0", "1.0.0", domain.StateUpToDate, "")
	// A version derived from the installed commit: Claude Code computes a new
	// one from the new commit, so an update replaces a copy whose files
	// differ. At the same commit it would not.
	exact := func(ref, cur, latest string, state domain.UpdateState, errMsg string) {
		t.Helper()
		if st := got["plugin:"+ref]; st.Current != cur || st.Latest != latest || st.State != state || st.Error != errMsg {
			t.Errorf("%s = %+v, want current %q latest %q state %s error %q", ref, st, cur, latest, state, errMsg)
		}
	}
	exact("moved@m1", shaA[:12], shaB[:12], domain.StateAvailable, "installed copy differs from upstream: README.md")
	exact("movedsame@m1", shaA[:12], shaA[:12], domain.StateUpToDate, "")
	exact("samecommit@m1", shaB[:12], "", domain.StateUnknown, "installed copy differs from upstream: README.md")

	pj := func(n string) string { return "plugins/" + n + "/.claude-plugin/plugin.json" }
	var all []string
	for _, n := range []string{"changed", "extra", "fmt", "gone", "link", "many", "marked", "missing", "moved", "movedsame", "noinstall", "same", "samecommit", "shaver", "versioned"} {
		all = append(all, pj(n))
	}
	calls := rem.callLog()
	slices.Sort(calls)
	want := []string{
		"fetch " + m1URL + "##" + manifestRel,
		// plugin.json first, then the files of those that declare no
		// version and are installed, then JSON files whose bytes differ.
		"fetchfiles " + m1URL + "#" + shaB + "#" + strings.Join(all, ","),
		"fetchfiles " + m1URL + "#" + shaB + "#plugins/fmt/.mcp.json",
		"listtree " + m1URL + "#" + shaB + "#plugins/changed,plugins/extra,plugins/fmt,plugins/gone,plugins/link,plugins/many,plugins/marked,plugins/missing,plugins/moved,plugins/movedsame,plugins/same,plugins/samecommit,plugins/shaver",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("remote calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestCheckClaudeFormat_VersionlessInRepoReadFails(t *testing.T) {
	cases := []struct {
		name, key, ref, errPrefix string
	}{
		{"listing", "listtree " + m1URL + "#" + shaB + "#plugins/changed,plugins/extra,plugins/fmt,plugins/gone,plugins/link,plugins/many,plugins/marked,plugins/missing,plugins/moved,plugins/movedsame,plugins/same,plugins/samecommit,plugins/shaver",
			"same@m1", "list the plugin's files in the marketplace repository: connection reset"},
		{"json", "fetchfiles " + m1URL + "#" + shaB + "#plugins/fmt/.mcp.json",
			"fmt@m1", "read the plugin's JSON files in the marketplace repository: connection reset"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rem, in := versionlessFixture(t)
			rem.errs = map[string]error{tc.key: errors.New("connection reset")}
			st := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))["plugin:"+tc.ref]
			if st.State != domain.StateUnknown || st.Error != tc.errPrefix {
				t.Errorf("%s = %+v, want unknown with %q", tc.ref, st, tc.errPrefix)
			}
		})
	}
}

func TestFilesUnder(t *testing.T) {
	tree := map[string]string{"x/a": "1", "x/b/c": "2", "xy/d": "3", "e": "4"}
	if got, want := filesUnder(tree, "x"), map[string]string{"a": "1", "b/c": "2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("under x: got %v, want %v", got, want)
	}
	if got := filesUnder(tree, "."); !reflect.DeepEqual(got, tree) {
		t.Errorf("under .: got %v, want the whole tree", got)
	}
}

// entryVersionManifest lists plugins from their own repositories whose
// entries declare a version.
const entryVersionManifest = `{"name": "m1", "plugins": [
  {"name": "ahead", "version": "1.0.0", "source": {"source": "url", "url": "https://example.com/ahead.git"}},
  {"name": "behind", "version": "2.0.0", "source": {"source": "github", "repo": "o/behind"}},
  {"name": "agree", "version": "3.0.0", "source": {"source": "url", "url": "https://example.com/agree.git"}},
  {"name": "fallback", "version": " 4.1.0 ", "source": {"source": "url", "url": "https://example.com/fallback.git"}},
  {"name": "unreachable", "version": "5.0.0", "source": {"source": "url", "url": "https://example.com/unreachable.git"}},
  {"name": "pinned", "version": "6.0.0", "source": {"source": "url", "url": "https://example.com/pinned.git", "sha": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
  {"name": "nocommit", "version": "7.0.0", "source": {"source": "git-subdir", "url": "https://example.com/mono.git", "path": "p/nocommit", "ref": "main"}},
  {"name": "placeholder", "version": "8.0.0", "source": {"source": "url", "url": "https://example.com/placeholder.git"}},
  {"name": "localsrc", "version": "1.0.0", "source": {"source": "directory", "path": "/opt/plugins/localsrc"}},
  {"name": "entrybumped", "version": "2.1.0", "source": {"source": "url", "url": "https://example.com/entrybumped.git"}},
  {"name": "entrydiffers", "version": "9.1.0", "source": {"source": "url", "url": "https://example.com/entrydiffers.git"}}
]}`

// A plugin from its own repository is compared with the version Claude Code
// computes for it there, even when its entry declares one: plugin.json's
// version first, then the entry's, then the commit. Its repository not
// answering makes it unknown.
func TestCheckClaudeFormat_PluginJSONWinsOverEntry(t *testing.T) {
	const pj = ".claude-plugin/plugin.json"
	manifest := func(body string) fakeFile { return fakeFile{data: []byte(body), sha: shaB} }
	rem := &fakeRemote{
		files: map[string]fakeFile{
			m1URL + "##" + manifestRel:                           {data: []byte(entryVersionManifest), sha: shaB},
			"https://example.com/ahead.git##" + pj:               manifest(`{"version": "1.1.0"}`),
			"https://github.com/o/behind.git##" + pj:             manifest(`{"version": "1.0.0"}`),
			"https://example.com/fallback.git##" + pj:            manifest(`{"name": "fallback"}`),
			"https://example.com/mono.git#main#p/nocommit/" + pj: manifest(`{"version": "7.1.0"}`),
			"https://example.com/placeholder.git##" + pj:         manifest(`{"version": "0.0.0"}`),
			"https://example.com/entrybumped.git##" + pj:         manifest(`{"name": "entrybumped"}`),
			"https://example.com/entrydiffers.git##" + pj:        manifest(`{"version": "9.0.0"}`),
		},
		shas: map[string]string{
			"https://example.com/ahead.git#":        shaB,
			"https://github.com/o/behind.git#":      shaB,
			"https://example.com/agree.git#":        shaB,
			"https://example.com/fallback.git#":     shaB,
			"https://example.com/placeholder.git#":  shaB,
			"https://example.com/entrybumped.git#":  shaB,
			"https://example.com/entrydiffers.git#": shaB,
		},
		errs: map[string]error{"ls https://example.com/unreachable.git#": errors.New("repository not found")},
	}
	in := m1Input(
		plugin("ahead@m1", "1.0.0", shaA),       // the entry lags plugin.json: an update
		plugin("behind@m1", "1.0.0", shaA),      // the entry is ahead of plugin.json: none
		plugin("agree@m1", "3.0.0", shaB),       // same commit: no plugin.json read
		plugin("fallback@m1", "4.0.0", shaA),    // plugin.json declares none: the entry decides
		plugin("unreachable@m1", "5.0.0", shaA), // its repository does not answer
		plugin("pinned@m1", "6.0.0", shaA),      // at the pinned commit: no network
		plugin("nocommit@m1", "7.0.0", ""),      // no installed commit: plugin.json at the ref
		plugin("placeholder@m1", "8.0.0", shaA), // a placeholder declares nothing either
		plugin("localsrc@m1", "0.9.0", ""),      // not a repository: the entry decides
		// Same commit, and the entry's version is not the installed one: only
		// plugin.json tells which of the two Claude Code takes.
		plugin("entrybumped@m1", "2.0.0", shaB),  // plugin.json declares none: the entry's
		plugin("entrydiffers@m1", "9.0.0", shaB), // plugin.json declares the installed one
	)
	got := statusByRef(t, CheckClaudeFormat(context.Background(), Options{Remote: rem}, in))

	check := func(ref, cur, latest string, state domain.UpdateState, errMsg string) {
		t.Helper()
		st := got["plugin:"+ref]
		if st.Current != cur || st.Latest != latest || st.State != state || st.Error != errMsg {
			t.Errorf("%s = %+v, want current %q latest %q state %s error %q", ref, st, cur, latest, state, errMsg)
		}
	}
	check("ahead@m1", "1.0.0", "1.1.0", domain.StateAvailable, "")
	check("behind@m1", "1.0.0", "1.0.0", domain.StateUpToDate, "")
	check("agree@m1", "3.0.0", "3.0.0", domain.StateUpToDate, "")
	check("fallback@m1", "4.0.0", "4.1.0", domain.StateAvailable, "")
	check("unreachable@m1", shaA, "", domain.StateUnknown, "repository not found")
	check("pinned@m1", "6.0.0", "6.0.0", domain.StateUpToDate, "")
	check("nocommit@m1", "7.0.0", "7.1.0", domain.StateAvailable, "")
	check("placeholder@m1", "8.0.0", "8.0.0", domain.StateUpToDate, "")
	check("localsrc@m1", "0.9.0", "1.0.0", domain.StateAvailable, "")
	check("entrybumped@m1", "2.0.0", "2.1.0", domain.StateAvailable, "")
	check("entrydiffers@m1", "9.0.0", "9.0.0", domain.StateUpToDate, "")

	calls := rem.callLog()
	slices.Sort(calls)
	want := []string{
		"fetch https://example.com/ahead.git##" + pj,
		"fetch https://example.com/entrybumped.git##" + pj,
		"fetch https://example.com/entrydiffers.git##" + pj,
		"fetch https://example.com/fallback.git##" + pj,
		"fetch https://example.com/mono.git#main#p/nocommit/" + pj + " in p/nocommit",
		"fetch https://example.com/placeholder.git##" + pj,
		"fetch https://github.com/o/behind.git##" + pj,
		"fetch " + m1URL + "##" + manifestRel,
		"ls https://example.com/agree.git#",
		"ls https://example.com/ahead.git#",
		"ls https://example.com/entrybumped.git#",
		"ls https://example.com/entrydiffers.git#",
		"ls https://example.com/fallback.git#",
		"ls https://example.com/placeholder.git#",
		"ls https://example.com/unreachable.git#",
		"ls https://github.com/o/behind.git#",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("remote calls =\n%v\nwant\n%v", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}
