package shared

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
)

// SkillLockEntry is one skill recorded by the shared skills installer.
type SkillLockEntry struct {
	Source     string // e.g. "owner/repo"
	SourceType string // e.g. "github"
	SourceURL  string // git clone URL
	Commit     string
	SkillPath  string // SKILL.md path inside the source repo
}

// SkillLock is the shared skills installer's lock file,
// ~/.agents/.skill-lock.json (version 3), keyed by skill name.
type SkillLock struct {
	Skills map[string]SkillLockEntry
}

// skillLockFile is the JSON shape of ~/.agents/.skill-lock.json. Keys artio
// does not use (version, dismissed, skillFolderHash, installedAt, ...) are
// ignored, so newer installers keep working.
type skillLockFile struct {
	Skills map[string]struct {
		Source     string `json:"source"`
		SourceType string `json:"sourceType"`
		SourceURL  string `json:"sourceUrl"`
		Commit     string `json:"commit"`
		SkillPath  string `json:"skillPath"`
	} `json:"skills"`
}

// skillLockPath returns the lock file path under home.
func skillLockPath(home string) string {
	return filepath.Join(home, ".agents", ".skill-lock.json")
}

// AgentsSkillsDir returns the shared installer's skills directory under home.
func AgentsSkillsDir(home string) string {
	return filepath.Join(home, ".agents", "skills")
}

// LoadSkillLock reads the shared installer's lock file under home. A missing
// file gives an empty lock; an unparsable one a *fsx.ParseError naming it.
func LoadSkillLock(home string) (SkillLock, error) {
	p := skillLockPath(home)
	b, err := os.ReadFile(p) //nolint:gosec // G304: fixed path under the user's home
	if errors.Is(err, fs.ErrNotExist) {
		return SkillLock{Skills: map[string]SkillLockEntry{}}, nil
	}
	if err != nil {
		return SkillLock{}, err
	}
	var f skillLockFile
	if err := json.Unmarshal(b, &f); err != nil {
		return SkillLock{}, &fsx.ParseError{Path: p, Err: err}
	}
	lock := SkillLock{Skills: make(map[string]SkillLockEntry, len(f.Skills))}
	for name, e := range f.Skills {
		lock.Skills[name] = SkillLockEntry{
			Source: e.Source, SourceType: e.SourceType, SourceURL: e.SourceURL,
			Commit: e.Commit, SkillPath: e.SkillPath,
		}
	}
	return lock, nil
}

// AnnotateShared returns a copy of skills in which each user skill that is a
// symlink into agentsSkillsDir is marked domain.OriginShared, with its
// source from lock when the lock records it (keyed by the directory name
// under agentsSkillsDir). Other skills are returned unchanged.
func AnnotateShared(skills []domain.Skill, lock SkillLock, agentsSkillsDir string) []domain.Skill {
	out := make([]domain.Skill, len(skills))
	for i, s := range skills {
		out[i] = s
		if !s.Symlink || s.Target == "" || (s.Origin != domain.OriginUser && s.Origin != "") {
			continue
		}
		key, ok := childOf(agentsSkillsDir, s.Target)
		if !ok {
			continue
		}
		out[i].Origin = domain.OriginShared
		if e, ok := lock.Skills[key]; ok {
			out[i].Source = &domain.SkillSource{Repo: e.Source, URL: e.SourceURL, Commit: e.Commit}
		}
	}
	return out
}

// childOf reports whether p lies inside dir and returns the first path
// element below dir. Paths are compared as given and, failing that, with
// symlinks resolved (e.g. macOS /var -> /private/var).
func childOf(dir, p string) (string, bool) {
	if dir == "" {
		return "", false
	}
	if c, ok := firstElem(dir, p); ok {
		return c, true
	}
	rd, err1 := filepath.EvalSymlinks(dir)
	rp, err2 := filepath.EvalSymlinks(p)
	if err1 != nil || err2 != nil {
		return "", false
	}
	return firstElem(rd, rp)
}

func firstElem(dir, p string) (string, bool) {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(p))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return first, true
}

// UpdateSharedSkill updates a shared-installer skill with the skills CLI
// (vercel-labs/skills; syntax checked against skills 1.9.1, whose
// docs/commands.md documents `skills update [names...] -g|-p|-y`):
//
//	npx --yes skills@1 update -g <name>
//
// npx's own --yes only skips npx's package-install prompt. The skills CLI's
// -y is never passed: it auto-detects the project scope instead of -g. The
// command runs in o.Home with empty stdin. npx is looked up on PATH; the
// tool's Binary override does not apply to it.
func UpdateSharedSkill(ctx context.Context, o Options, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	if strings.HasPrefix(name, "-") {
		return domain.OpResult{}, fmt.Errorf("%w: skill name %q must not start with '-'", domain.ErrInvalidArgument, name)
	}
	npx := o
	npx.Binary = ""
	bin := ResolveBinary(npx, []string{"npx"}, nil)
	return run(ctx, o, execx.Cmd{
		Path: bin,
		Args: []string{"--yes", "skills@1", "update", "-g", name},
		Dir:  o.Home,
	})
}
