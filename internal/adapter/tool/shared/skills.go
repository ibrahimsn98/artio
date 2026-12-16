package shared

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// skillFile is the file that makes a directory a skill.
const skillFile = "SKILL.md"

// trashDir is where tools park deleted skills; it is never listed.
const trashDir = ".trash"

// ParseSkillFile reads a SKILL.md. The YAML frontmatter between a leading
// "---" line and the next "---" line is decoded into front; body is the
// rest. A file without (terminated) frontmatter is all body, with a nil
// front.
func ParseSkillFile(path string) (front map[string]any, body string, err error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: reading skill files under tool dirs is the purpose
	if err != nil {
		return nil, "", err
	}
	yml, rest, ok := splitFrontmatter(b)
	if !ok {
		return nil, string(b), nil
	}
	front = map[string]any{}
	if err := yaml.Unmarshal(yml, &front); err != nil {
		return nil, "", fmt.Errorf("parse frontmatter of %s: %w", path, err)
	}
	if front == nil { // a frontmatter holding only "null"
		front = map[string]any{}
	}
	return front, string(rest), nil
}

// splitFrontmatter splits b at its "---" delimiter lines. ok is false when b
// does not open with one or the frontmatter is not closed.
func splitFrontmatter(b []byte) (yml, rest []byte, ok bool) {
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	first, after, found := cutLine(b)
	if !found || !isDelimiter(first) {
		return nil, nil, false
	}
	for pos := 0; pos < len(after); {
		line, next, found := cutLine(after[pos:])
		if isDelimiter(line) {
			if !found {
				return after[:pos], nil, true
			}
			return after[:pos], next, true
		}
		if !found {
			break
		}
		pos = len(after) - len(next)
	}
	return nil, nil, false
}

// cutLine returns the line at the start of b (without its line break) and
// the bytes after the break. found is false when b has no line break.
func cutLine(b []byte) (line, rest []byte, found bool) {
	line, rest, found = bytes.Cut(b, []byte("\n"))
	return bytes.TrimSuffix(line, []byte("\r")), rest, found
}

func isDelimiter(line []byte) bool {
	return string(bytes.TrimRight(line, " \t")) == "---"
}

// ScanOptions says how ScanSkills labels the skills it finds.
type ScanOptions struct {
	// Origin labels each skill; empty means domain.OriginUser.
	Origin domain.SkillOrigin
	// PluginID is set on each skill (for OriginPlugin).
	PluginID string
	// ReadOnly marks each skill read-only.
	ReadOnly bool
	// SkipDot skips entries whose name starts with ".".
	SkipDot bool
	// SystemDir names a subdirectory (e.g. ".system") whose skills are
	// listed as OriginSystem and ReadOnly, even with SkipDot.
	SystemDir string
}

// ScanSkills lists the skills in dir: subdirectories, or symlinks to
// directories, that hold a SKILL.md. ".trash" is never listed. A missing dir
// gives nil, nil. A skill whose frontmatter does not parse is still listed,
// without a description. The result is sorted by name.
func ScanSkills(dir string, o ScanOptions) ([]domain.Skill, error) {
	if o.Origin == "" {
		o.Origin = domain.OriginUser
	}
	skills, err := scanDir(dir, o)
	if err != nil {
		return nil, err
	}
	if o.SystemDir != "" {
		sys := o
		sys.Origin, sys.PluginID, sys.ReadOnly = domain.OriginSystem, "", true
		more, err := scanDir(filepath.Join(dir, o.SystemDir), sys)
		if err != nil {
			return nil, err
		}
		skills = append(skills, more...)
	}
	slices.SortStableFunc(skills, func(a, b domain.Skill) int { return strings.Compare(a.Name, b.Name) })
	return skills, nil
}

// scanDir lists the skills directly inside dir, skipping the system dir.
func scanDir(dir string, o ScanOptions) ([]domain.Skill, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list skills in %s: %w", dir, err)
	}
	var skills []domain.Skill
	for _, e := range entries {
		name := e.Name()
		if name == trashDir || name == o.SystemDir || (o.SkipDot && strings.HasPrefix(name, ".")) {
			continue
		}
		s, ok := readSkill(dir, name, o)
		if ok {
			skills = append(skills, s)
		}
	}
	return skills, nil
}

// readSkill builds the skill at dir/name; ok is false when it is not one.
func readSkill(dir, name string, o ScanOptions) (domain.Skill, bool) {
	p := filepath.Join(dir, name)
	lst, err := os.Lstat(p)
	if err != nil {
		return domain.Skill{}, false
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return domain.Skill{}, false
	}
	if st, err := os.Stat(filepath.Join(p, skillFile)); err != nil || !st.Mode().IsRegular() {
		return domain.Skill{}, false
	}
	s := domain.Skill{
		Name: name, Path: p, Origin: o.Origin, PluginID: o.PluginID,
		ReadOnly: o.ReadOnly, Scope: domain.ScopeUser,
	}
	if lst.Mode()&fs.ModeSymlink != 0 {
		s.Symlink = true
		if target, err := os.Readlink(p); err == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
			s.Target = filepath.Clean(target)
		}
	}
	if front, _, err := ParseSkillFile(filepath.Join(p, skillFile)); err == nil {
		s.Description, _ = front["description"].(string)
	}
	return s, true
}

// DeleteSkill deletes the skill name from root: a symlink loses only the
// link, a directory is removed with its contents. The name must pass
// domain.ValidateSkillName and the path must stay inside root. Anything
// other than a symlink or a directory holding a SKILL.md gives
// domain.ErrNotFound.
func DeleteSkill(root, name string) (domain.OpResult, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return domain.OpResult{}, err
	}
	if root == "" {
		return domain.OpResult{}, fmt.Errorf("%w: empty skills directory", domain.ErrInvalidArgument)
	}
	p := filepath.Join(root, name)
	if rel, err := filepath.Rel(root, p); err != nil || rel != name {
		return domain.OpResult{}, fmt.Errorf("%w: skill %q escapes %s", domain.ErrInvalidArgument, name, root)
	}
	lst, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.OpResult{}, fmt.Errorf("%w: skill %q in %s", domain.ErrNotFound, name, root)
	}
	if err != nil {
		return domain.OpResult{}, err
	}
	switch {
	case lst.Mode()&fs.ModeSymlink != 0:
		err = os.Remove(p)
	case lst.IsDir():
		if st, serr := os.Stat(filepath.Join(p, skillFile)); serr != nil || !st.Mode().IsRegular() {
			return domain.OpResult{}, fmt.Errorf("%w: %s has no %s", domain.ErrNotFound, p, skillFile)
		}
		err = os.RemoveAll(p)
	default:
		return domain.OpResult{}, fmt.Errorf("%w: %s is not a skill directory", domain.ErrNotFound, p)
	}
	if err != nil {
		return domain.OpResult{}, fmt.Errorf("delete skill %s: %w", p, err)
	}
	return domain.OpResult{File: p}, nil
}

// SkillDetailOf reads s's SKILL.md into a SkillDetail. A missing file gives
// domain.ErrNotFound.
func SkillDetailOf(s domain.Skill) (domain.SkillDetail, error) {
	p := filepath.Join(s.Path, skillFile)
	front, body, err := ParseSkillFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return domain.SkillDetail{}, fmt.Errorf("%w: %s", domain.ErrNotFound, p)
	}
	if err != nil {
		return domain.SkillDetail{}, err
	}
	return domain.SkillDetail{Skill: s, Frontmatter: front, Body: body}, nil
}
