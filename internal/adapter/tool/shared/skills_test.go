package shared

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestParseSkillFile(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name      string
		content   string
		wantFront map[string]any
		wantBody  string
	}{
		{
			name:      "frontmatter",
			content:   "---\nname: a\ndescription: Does a.\nmetadata:\n  tags: [x, y]\n---\n# A\n\nBody.\n",
			wantFront: map[string]any{"name": "a", "description": "Does a.", "metadata": map[string]any{"tags": []any{"x", "y"}}},
			wantBody:  "# A\n\nBody.\n",
		},
		{
			name:      "crlf",
			content:   "---\r\nname: a\r\n---\r\nBody.\r\n",
			wantFront: map[string]any{"name": "a"},
			wantBody:  "Body.\r\n",
		},
		{
			name:      "byte order mark",
			content:   "\ufeff---\nname: a\n---\nBody.\n",
			wantFront: map[string]any{"name": "a"},
			wantBody:  "Body.\n",
		},
		{
			name:      "empty frontmatter",
			content:   "---\n---\nBody.\n",
			wantFront: map[string]any{},
			wantBody:  "Body.\n",
		},
		{
			name:     "no frontmatter",
			content:  "# Just markdown\n---\nnot: yaml\n",
			wantBody: "# Just markdown\n---\nnot: yaml\n",
		},
		{
			name:     "unterminated frontmatter is body",
			content:  "---\nname: a\n",
			wantBody: "---\nname: a\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, tc.name+".md")
			writeFile(t, p, tc.content)
			front, body, err := ParseSkillFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(front, tc.wantFront) {
				t.Fatalf("front = %#v, want %#v", front, tc.wantFront)
			}
			if body != tc.wantBody {
				t.Fatalf("body = %q, want %q", body, tc.wantBody)
			}
		})
	}
}

func TestParseSkillFile_Errors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.md")
	writeFile(t, bad, "---\nname: [unclosed\n---\nBody\n")
	if _, _, err := ParseSkillFile(bad); err == nil {
		t.Fatal("want an error for invalid YAML")
	}
	list := filepath.Join(dir, "list.md")
	writeFile(t, list, "---\n- a\n- b\n---\n")
	if _, _, err := ParseSkillFile(list); err == nil {
		t.Fatal("want an error for a non-mapping frontmatter")
	}
	if _, _, err := ParseSkillFile(filepath.Join(dir, "missing.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: err = %v", err)
	}
}

func TestScanSkills_FrontmatterAndSymlink(t *testing.T) {
	home := copyHome(t)
	dir := filepath.Join(home, ".claude", "skills")
	got, err := ScanSkills(dir, ScanOptions{Origin: domain.OriginUser, SkipDot: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Skill{
		{
			Name: "a", Description: "Writes things down.", Path: filepath.Join(dir, "a"),
			Origin: domain.OriginUser, Scope: domain.ScopeUser,
		},
		{
			Name: "b", Description: "Shared skill installed by the skills CLI.", Path: filepath.Join(dir, "b"),
			Target: filepath.Join(home, ".agents", "skills", "b"), Symlink: true,
			Origin: domain.OriginUser, Scope: domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ScanSkills =\n%+v\nwant\n%+v", got, want)
	}
}

func TestScanSkills_TrashSkippedWithoutSkipDot(t *testing.T) {
	home := copyHome(t)
	got, err := ScanSkills(filepath.Join(home, ".claude", "skills"), ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got {
		if s.Name == ".trash" || s.Name == "x" {
			t.Fatalf(".trash listed: %+v", got)
		}
	}
	if len(got) != 2 || got[0].Origin != domain.OriginUser {
		t.Fatalf("got %+v, want a and b with the user origin by default", got)
	}
}

func TestScanSkills_SystemDirReadOnly(t *testing.T) {
	home := copyHome(t)
	dir := filepath.Join(home, ".codex", "skills")
	got, err := ScanSkills(dir, ScanOptions{Origin: domain.OriginUser, SkipDot: true, SystemDir: ".system"})
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Skill{
		{
			Name: "sys1", Description: "Built-in skill.", Path: filepath.Join(dir, ".system", "sys1"),
			Origin: domain.OriginSystem, ReadOnly: true, Scope: domain.ScopeUser,
		},
		{
			Name: "u1", Description: "User skill.", Path: filepath.Join(dir, "u1"),
			Origin: domain.OriginUser, Scope: domain.ScopeUser,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ScanSkills =\n%+v\nwant\n%+v", got, want)
	}
}

func TestScanSkills_PluginOrigin(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "ps", "SKILL.md"), "---\ndescription: From a plugin.\n---\n")
	got, err := ScanSkills(dir, ScanOptions{Origin: domain.OriginPlugin, PluginID: "p@m", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Origin != domain.OriginPlugin || got[0].PluginID != "p@m" || !got[0].ReadOnly {
		t.Fatalf("got %+v", got)
	}
}

func TestScanSkills_BrokenFrontmatterStillListed(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "odd", "SKILL.md"), "---\ndescription: [unclosed\n---\n")
	got, err := ScanSkills(dir, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "odd" || got[0].Description != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestScanSkills_MissingDir(t *testing.T) {
	got, err := ScanSkills(filepath.Join(t.TempDir(), "nope"), ScanOptions{})
	if err != nil || got != nil {
		t.Fatalf("got %v, %v; want nil, nil", got, err)
	}
}

func TestDeleteSkill_SymlinkRemovesLinkOnly(t *testing.T) {
	home := copyHome(t)
	root := filepath.Join(home, ".claude", "skills")
	res, err := DeleteSkill(root, "b")
	if err != nil {
		t.Fatal(err)
	}
	if res.File != filepath.Join(root, "b") {
		t.Fatalf("File = %q", res.File)
	}
	if _, err := os.Lstat(filepath.Join(root, "b")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "b", "SKILL.md")); err != nil {
		t.Fatalf("link target removed: %v", err)
	}
}

func TestDeleteSkill_RemovesDirectory(t *testing.T) {
	home := copyHome(t)
	root := filepath.Join(home, ".claude", "skills")
	if _, err := DeleteSkill(root, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "a")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dir still present: %v", err)
	}
}

func TestDeleteSkill_RejectsTraversal(t *testing.T) {
	home := copyHome(t)
	root := filepath.Join(home, ".claude", "skills")
	// A sibling directory that a traversal would reach.
	victim := filepath.Join(home, ".claude", "etc")
	writeFile(t, filepath.Join(victim, "SKILL.md"), "x")
	for _, name := range []string{"../etc", "..", ".", "", "a/../../etc", `..\etc`, ".trash", "/etc"} {
		_, err := DeleteSkill(root, name)
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("DeleteSkill(%q) err = %v, want ErrInvalidArgument", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(victim, "SKILL.md")); err != nil {
		t.Fatalf("victim touched: %v", err)
	}
}

func TestDeleteSkill_NotASkill(t *testing.T) {
	home := copyHome(t)
	root := filepath.Join(home, ".claude", "skills")
	for _, name := range []string{"missing", "not-a-skill", "notes.txt"} {
		if _, err := DeleteSkill(root, name); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("DeleteSkill(%q) err = %v, want ErrNotFound", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "not-a-skill", "README.md")); err != nil {
		t.Fatalf("non-skill dir removed: %v", err)
	}
}

func TestSkillDetailOf(t *testing.T) {
	home := copyHome(t)
	s := domain.Skill{Name: "b", Path: filepath.Join(home, ".claude", "skills", "b"), Symlink: true}
	d, err := SkillDetailOf(s)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "b" || !d.Symlink || d.Frontmatter["name"] != "b" || d.Body != "Body of b.\n" {
		t.Fatalf("detail = %+v", d)
	}
	_, err = SkillDetailOf(domain.Skill{Name: "gone", Path: filepath.Join(home, "gone")})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: err = %v, want ErrNotFound", err)
	}
}
