package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, root, folder, content string) string {
	t.Helper()
	dir := filepath.Join(root, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func skillFile(front ...string) string {
	return "---\n" + strings.Join(front, "\n") + "\n---\n\nBody text.\n"
}

func resolved(t *testing.T, dir string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func hasWarning(s *Set, part string) bool {
	for _, w := range s.Warnings {
		if strings.Contains(w, part) {
			return true
		}
	}
	return false
}

func TestScan_ValidSkill(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "release-notes", skillFile("name: release-notes", "description: Writes notes."))

	s := Scan(proj, "", nil)
	if len(s.Skills) != 1 {
		t.Fatalf("got %d skills, want 1 (warnings %q)", len(s.Skills), s.Warnings)
	}
	sk := s.Skills[0]
	if sk.Name != "release-notes" || sk.Description != "Writes notes." || sk.Source != SourceProject {
		t.Errorf("got %+v", sk)
	}
	if sk.Dir != resolved(t, dir) || sk.Path != filepath.Join(sk.Dir, "SKILL.md") {
		t.Errorf("Dir %q Path %q, want Dir %q", sk.Dir, sk.Path, resolved(t, dir))
	}
	if len(s.Warnings) != 0 {
		t.Errorf("warnings %q, want none", s.Warnings)
	}
}

func TestScan_NameFallsBackToFolder(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "release-notes", skillFile("description: Writes notes."))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 1 || s.Skills[0].Name != "release-notes" {
		t.Fatalf("got %+v", s.Skills)
	}
}

func TestScan_NameDiffersFromFolder(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "notes", skillFile("name: release-notes", "description: Writes notes."))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 1 || s.Skills[0].Name != "release-notes" {
		t.Fatalf("got %+v", s.Skills)
	}
	if len(s.Warnings) != 1 || !hasWarning(s, "differs from the folder name") {
		t.Errorf("warnings %q", s.Warnings)
	}
}

func TestScan_BadName(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("name: Release_Notes", "description: d"))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || !hasWarning(s, "name") {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_LongName(t *testing.T) {
	proj := t.TempDir()
	long := strings.Repeat("a", MaxNameChars+1)
	writeSkill(t, proj, long, skillFile("description: d"))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || !hasWarning(s, "name") {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestValidName(t *testing.T) {
	good := []string{"a", "release-notes", "a1-b2", strings.Repeat("a", MaxNameChars)}
	bad := []string{"", "-a", "a-", "a--b", "A", "a_b", "a b", "a.b", strings.Repeat("a", MaxNameChars+1), "a\u202e"}
	for _, n := range good {
		if !ValidName(n) {
			t.Errorf("ValidName(%q) = false", n)
		}
	}
	for _, n := range bad {
		if ValidName(n) {
			t.Errorf("ValidName(%q) = true", n)
		}
	}
}

func TestScan_MissingDescription(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("name: x"))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || !hasWarning(s, "no description") {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_BadYAML(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("name: x", "description: [unclosed"))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || !hasWarning(s, "frontmatter") {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_NoFrontmatter(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", "# Title\n\nname: x\ndescription: d\n")
	writeSkill(t, proj, "y", "---\nname: y\ndescription: d\n")
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || len(s.Warnings) != 2 || !hasWarning(s, "frontmatter") {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_CRLF(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", "---\r\nname: x\r\ndescription: d\r\n---\r\nBody\r\n")
	s := Scan(proj, "", nil)
	if len(s.Skills) != 1 || s.Skills[0].Description != "d" {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_BlockScalarDescription(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("name: x", "description: >", "  Line one", "  line two"))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 1 || s.Skills[0].Description != "Line one line two" {
		t.Fatalf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_ExtraFieldsIgnored(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile(
		"name: x",
		"description: d",
		"license: MIT",
		"allowed-tools: Bash Read",
		"when_to_use: \"when: a colon\"",
		"metadata:",
		"  openclaw:",
		"    requires: [git]",
	))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 1 || len(s.Warnings) != 0 {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_DescriptionCleaned(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("name: x", "description: \"a\\abc\u202ed\""))
	writeSkill(t, proj, "y", skillFile("name: y", "description: "+strings.Repeat("é", 2000)))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 2 {
		t.Fatalf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
	if got := s.Skills[0].Description; got != "abcd" {
		t.Errorf("x description %q, want %q", got, "abcd")
	}
	if got := []rune(s.Skills[1].Description); len(got) != MaxDescriptionChars {
		t.Errorf("y description has %d runes, want %d", len(got), MaxDescriptionChars)
	}
}

func TestScan_ProjectBeatsUser(t *testing.T) {
	proj, user := t.TempDir(), t.TempDir()
	pdir := writeSkill(t, proj, "x", skillFile("name: x", "description: project"))
	udir := writeSkill(t, user, "x", skillFile("name: x", "description: user"))
	s := Scan(proj, user, nil)
	if len(s.Skills) != 1 || s.Skills[0].Dir != resolved(t, pdir) || s.Skills[0].Source != SourceProject {
		t.Fatalf("skills %+v", s.Skills)
	}
	if !hasWarning(s, filepath.Join(udir, "SKILL.md")) {
		t.Errorf("warnings %q, want one naming the user skill", s.Warnings)
	}
}

func TestScan_ProjectBeatsUserSymlink(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	writeSkill(t, proj, "x", skillFile("name: x", "description: project"))
	real := writeSkill(t, filepath.Join(root, "real"), "x", skillFile("name: x", "description: user"))
	user := filepath.Join(root, "user")
	if err := os.MkdirAll(user, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(user, "x")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	s := Scan(proj, user, nil)
	want := "skill " + filepath.Join(user, "x", "SKILL.md") + ": a project skill has the same name, skipped"
	if len(s.Warnings) != 1 || s.Warnings[0] != want {
		t.Errorf("warnings %q, want [%q]", s.Warnings, want)
	}
}

func TestScan_Symlink(t *testing.T) {
	root := t.TempDir()
	real := writeSkill(t, filepath.Join(root, "real"), "x", skillFile("description: d"))
	user := filepath.Join(root, "user")
	if err := os.MkdirAll(user, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(user, "x")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	s := Scan("", user, nil)
	if len(s.Skills) != 1 || s.Skills[0].Dir != resolved(t, real) || s.Skills[0].Source != SourceUser {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_SameTargetTwice(t *testing.T) {
	root := t.TempDir()
	real := writeSkill(t, filepath.Join(root, "real"), "x", skillFile("description: d"))
	user := filepath.Join(root, "user")
	if err := os.MkdirAll(user, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		if err := os.Symlink(real, filepath.Join(user, name)); err != nil {
			t.Skip("symlinks not supported:", err)
		}
	}
	s := Scan("", user, nil)
	if len(s.Skills) != 1 || len(s.Warnings) != 0 {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_HiddenFolderSkipped(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, ".hidden", skillFile("name: hidden", "description: d"))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || len(s.Warnings) != 0 {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_FolderWithoutSkillFile(t *testing.T) {
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "README.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || len(s.Warnings) != 0 {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_UnusableSkillFile(t *testing.T) {
	link := func(target, path string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.Symlink(target, path)
	}
	cases := []struct {
		name string
		make func(folder string) error
		file string
		want string
	}{
		{"SKILL.md is a folder", func(f string) error { return os.MkdirAll(filepath.Join(f, "SKILL.md"), 0o755) },
			"SKILL.md", "not a regular file, skipped"},
		{"SKILL.md is a broken symlink", func(f string) error { return link("gone", filepath.Join(f, "SKILL.md")) },
			"SKILL.md", "broken symlink, skipped"},
		{"the skill folder is a broken symlink", func(f string) error { return link("gone", f) },
			"", "broken symlink, skipped"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proj := t.TempDir()
			folder := filepath.Join(proj, "x")
			if err := tc.make(folder); err != nil {
				t.Skip("symlinks not supported:", err)
			}
			s := Scan(proj, "", nil)
			want := "skill " + filepath.Join(folder, tc.file) + ": " + tc.want
			if len(s.Skills) != 0 || len(s.Warnings) != 1 || s.Warnings[0] != want {
				t.Errorf("skills %+v warnings %q, want [%q]", s.Skills, s.Warnings, want)
			}
		})
	}
}

func TestScan_MissingDirs(t *testing.T) {
	root := t.TempDir()
	s := Scan(filepath.Join(root, "nope"), filepath.Join(root, "nope2"), nil)
	if len(s.Skills) != 0 || len(s.Warnings) != 0 {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_Disabled(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "a", skillFile("description: d"))
	writeSkill(t, proj, "b", skillFile("description: d"))
	s := Scan(proj, "", []string{"a"})
	if _, ok := s.Get("a"); ok {
		t.Error("Get(a) found a disabled skill")
	}
	if _, ok := s.Get("b"); !ok {
		t.Error("Get(b) not found")
	}
	if len(s.Skills) != 2 || !s.Skills[0].Disabled || s.Skills[0].Name != "a" {
		t.Errorf("skills %+v", s.Skills)
	}
	if en := s.Enabled(); len(en) != 1 || en[0].Name != "b" {
		t.Errorf("Enabled() = %+v", en)
	}
}

func TestScan_Sorted(t *testing.T) {
	proj, user := t.TempDir(), t.TempDir()
	writeSkill(t, proj, "b", skillFile("description: d"))
	writeSkill(t, user, "a", skillFile("description: d"))
	s := Scan(proj, user, nil)
	if len(s.Skills) != 2 || s.Skills[0].Name != "a" || s.Skills[1].Name != "b" {
		t.Errorf("skills %+v", s.Skills)
	}
}

func TestNilSet(t *testing.T) {
	var s *Set
	if _, ok := s.Get("x"); ok {
		t.Error("nil Get found a skill")
	}
	if len(s.Enabled()) != 0 {
		t.Error("nil Enabled not empty")
	}
}

func TestScan_NoControlCharsInText(t *testing.T) {
	proj := t.TempDir()
	bad := "bad\x1b]0;PWNED\x07"
	if err := os.MkdirAll(filepath.Join(proj, bad), 0o755); err != nil {
		t.Skip("file system refuses the name:", err)
	}
	writeSkill(t, proj, bad, skillFile("name: bad", "description: d"))
	writeSkill(t, proj, bad+"2", skillFile("name: x2"))
	s := Scan(proj, "", nil)
	if len(s.Warnings) < 2 {
		t.Fatalf("warnings %q, want at least 2", s.Warnings)
	}
	for _, text := range append(s.Warnings, s.Describe(true)) {
		if strings.ContainsAny(text, "\x1b\x07") {
			t.Errorf("raw control character in %q", text)
		}
	}
	if err := os.Remove(filepath.Join(proj, bad, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("bad"); err == nil || strings.ContainsAny(err.Error(), "\x1b\x07") {
		t.Errorf("Load error = %q, want one with no raw control character", err)
	}
}

func TestScan_TooLargeSkipped(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("description: d")+strings.Repeat("y", MaxBodyBytes))
	s := Scan(proj, "", nil)
	if len(s.Skills) != 0 || !hasWarning(s, "too large") {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_RealFolderBeforeAlias(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "notes", skillFile("description: d"))
	if err := os.Symlink(dir, filepath.Join(proj, "alias")); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	s := Scan(proj, "", nil)
	if len(s.Skills) != 1 || s.Skills[0].Name != "notes" || len(s.Warnings) != 0 {
		t.Errorf("skills %+v warnings %q, want only notes", s.Skills, s.Warnings)
	}
}

func TestScan_SameNameWarningNamesTheSource(t *testing.T) {
	proj, user := t.TempDir(), t.TempDir()
	writeSkill(t, user, "a", skillFile("name: a", "description: d"))
	writeSkill(t, user, "b", skillFile("name: a", "description: d"))
	s := Scan(proj, user, nil)
	if len(s.Skills) != 1 || !hasWarning(s, "another user skill has the same name") || hasWarning(s, "a project skill") {
		t.Errorf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
}

func TestScan_ToleratesBOMAndTrailingSpaces(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "bom", "\ufeff---\nname: bom\ndescription: d\n---\n\nBody text.\n")
	writeSkill(t, proj, "spaces", "--- \nname: spaces\ndescription: d\n---\t\n\nBody text.\n")
	s := Scan(proj, "", nil)
	if len(s.Skills) != 2 || len(s.Warnings) != 0 {
		t.Fatalf("skills %+v warnings %q", s.Skills, s.Warnings)
	}
	for _, name := range []string{"bom", "spaces"} {
		text, err := s.Load(name)
		if err != nil || strings.Contains(text, "description: d") || !strings.Contains(text, "Body text.") {
			t.Errorf("Load(%s) = %q, %v; want the body only", name, text, err)
		}
	}
}
