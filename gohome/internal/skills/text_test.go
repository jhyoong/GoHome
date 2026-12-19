package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListText_Format(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "b", skillFile("description: Second."))
	writeSkill(t, proj, "a", skillFile("description: First."))
	s := Scan(proj, "", nil)

	want := listIntro + "\n\n<available_skills>\n" +
		"<skill><name>a</name><description>First.</description></skill>\n" +
		"<skill><name>b</name><description>Second.</description></skill>\n" +
		"</available_skills>"
	if got := s.ListText(); got != want {
		t.Errorf("ListText() =\n%s\nwant\n%s", got, want)
	}
	for _, sk := range s.Skills {
		if !sk.Listed {
			t.Errorf("%s not Listed", sk.Name)
		}
	}
}

func TestListText_Intro(t *testing.T) {
	want := "Skills hold instructions for specific kinds of tasks. When a task matches a skill's description, call the skill tool with the skill's name before you start, and follow the instructions it returns. If a skill's text is already in the conversation, follow it without loading it again."
	if listIntro != want {
		t.Errorf("listIntro = %q", listIntro)
	}
}

func TestListText_Escapes(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "a", skillFile("description: a < b & c > d"))
	s := Scan(proj, "", nil)
	if got := s.ListText(); !strings.Contains(got, "<description>a &lt; b &amp; c &gt; d</description>") {
		t.Errorf("ListText() = %s", got)
	}
}

func TestListText_Cap(t *testing.T) {
	proj := t.TempDir()
	for i := range 30 {
		writeSkill(t, proj, fmt.Sprintf("s%02d", i), skillFile("description: "+strings.Repeat("x", 300)))
	}
	s := Scan(proj, "", nil)
	list := s.ListText()
	entries := 0
	size := 0
	for line := range strings.SplitSeq(list, "\n") {
		if strings.HasPrefix(line, "<skill>") {
			entries++
			size += len(line)
		}
	}
	if size > MaxListChars {
		t.Errorf("entries use %d characters, cap %d", size, MaxListChars)
	}
	if entries == 0 || entries == 30 {
		t.Fatalf("listed %d of 30", entries)
	}
	for i, sk := range s.Skills {
		if sk.Listed != (i < entries) {
			t.Errorf("%s Listed = %v, entries %d", sk.Name, sk.Listed, entries)
		}
	}
	if !hasWarning(s, "s29") || !hasWarning(s, fmt.Sprintf("s%02d", entries)) {
		t.Errorf("warnings %q, want one naming the skills left out", s.Warnings)
	}
}

func TestListText_Empty(t *testing.T) {
	if got := Scan(t.TempDir(), "", nil).ListText(); got != "" {
		t.Errorf("ListText() = %q, want empty", got)
	}
	var nilSet *Set
	if got := nilSet.ListText(); got != "" {
		t.Errorf("nil ListText() = %q", got)
	}
}

func TestListText_SkipsDisabled(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "a", skillFile("description: d"))
	writeSkill(t, proj, "b", skillFile("description: d"))
	s := Scan(proj, "", []string{"a"})
	if got := s.ListText(); strings.Contains(got, "<name>a</name>") || !strings.Contains(got, "<name>b</name>") {
		t.Errorf("ListText() = %s", got)
	}
	if s.Skills[0].Listed {
		t.Error("disabled skill is Listed")
	}
	if got := Scan(proj, "", []string{"a", "b"}).ListText(); got != "" {
		t.Errorf("all disabled: ListText() = %q", got)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoad_Output(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", "---\nname: x\ndescription: d\n---\n\nStep one.\nStep two.\n")
	writeFile(t, filepath.Join(dir, "references", "a.md"), "a")
	writeFile(t, filepath.Join(dir, "scripts", "b.sh"), "b")
	writeFile(t, filepath.Join(dir, ".hidden"), "h")
	writeFile(t, filepath.Join(dir, ".git", "config"), "h")
	s := Scan(proj, "", nil)

	got, err := s.Load("x")
	if err != nil {
		t.Fatal(err)
	}
	real := resolved(t, dir)
	want := `<skill name="x" dir="` + real + `">` + "\n" +
		"Paths in this skill are relative to " + real + ".\n\n" +
		"Files in this skill:\nreferences/a.md\nscripts/b.sh\n\n" +
		"Step one.\nStep two.\n" +
		"</skill>"
	if got != want {
		t.Errorf("Load() =\n%s\nwant\n%s", got, want)
	}
}

func TestLoad_NoFiles(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("description: d"))
	got, err := Scan(proj, "", nil).Load("x")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "Files in this skill") {
		t.Errorf("Load() lists files for a skill with none:\n%s", got)
	}
}

func TestLoad_FileListCap(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", skillFile("description: d"))
	for i := range 25 {
		writeFile(t, filepath.Join(dir, "refs", fmt.Sprintf("f%02d.md", i)), "x")
	}
	got, err := Scan(proj, "", nil).Load("x")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "refs/f"); n != MaxFileList {
		t.Errorf("listed %d files, want %d", n, MaxFileList)
	}
}

func TestLoad_Unknown(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "a", skillFile("description: d"))
	writeSkill(t, proj, "b", skillFile("description: d"))
	_, err := Scan(proj, "", nil).Load("nope")
	if err == nil || !strings.Contains(err.Error(), "unknown skill") || !strings.Contains(err.Error(), "a, b") {
		t.Errorf("err = %v", err)
	}
}

func TestLoad_Disabled(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "a", skillFile("description: d"))
	writeSkill(t, proj, "b", skillFile("description: d"))
	_, err := Scan(proj, "", []string{"a"}).Load("a")
	if err == nil || !strings.Contains(err.Error(), "unknown skill") || strings.Contains(err.Error(), "a, b") {
		t.Errorf("err = %v", err)
	}
}

func TestLoad_TooLarge(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", skillFile("description: d"))
	s := Scan(proj, "", nil)
	big := skillFile("description: d") + strings.Repeat("x", MaxBodyBytes)
	writeFile(t, filepath.Join(dir, "SKILL.md"), big[:MaxBodyBytes+1])
	_, err := s.Load("x")
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("err = %v", err)
	}
}

func TestLoad_ExactlyAtLimit(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", skillFile("description: d"))
	s := Scan(proj, "", nil)
	big := skillFile("description: d") + strings.Repeat("x", MaxBodyBytes)
	writeFile(t, filepath.Join(dir, "SKILL.md"), big[:MaxBodyBytes])
	if _, err := s.Load("x"); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestLoad_ReadsFresh(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", skillFile("description: d"))
	s := Scan(proj, "", nil)
	writeFile(t, filepath.Join(dir, "SKILL.md"), "---\ndescription: d\n---\nNew body.\n")
	got, err := s.Load("x")
	if err != nil || !strings.Contains(got, "New body.") {
		t.Errorf("Load() = %q, %v", got, err)
	}
}

func TestLoad_FileGone(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", skillFile("description: d"))
	s := Scan(proj, "", nil)
	if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("x"); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Errorf("err = %v", err)
	}
}

func TestExpand(t *testing.T) {
	proj := t.TempDir()
	writeSkill(t, proj, "x", skillFile("description: d"))
	writeSkill(t, proj, "off", skillFile("description: d"))
	s := Scan(proj, "", []string{"off"})

	for _, text := range []string{"/x fix it", "/x", "/x\nmore"} {
		name, loaded, ok, err := s.Expand(text)
		if !ok || err != nil || name != "x" || !strings.HasPrefix(loaded, `<skill name="x"`) {
			t.Errorf("Expand(%q) = %q, %q, %v, %v", text, name, loaded, ok, err)
		}
	}
	for _, text := range []string{"x fix", "/unknown", "/xy", "hello /x", "/off", "", "/"} {
		if _, _, ok, _ := s.Expand(text); ok {
			t.Errorf("Expand(%q) ok", text)
		}
	}
	var nilSet *Set
	if _, _, ok, _ := nilSet.Expand("/x"); ok {
		t.Error("nil Expand ok")
	}
}

func TestExpand_LoadFails(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", skillFile("description: d"))
	s := Scan(proj, "", nil)
	if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	name, _, ok, err := s.Expand("/x go")
	if !ok || err == nil || name != "x" {
		t.Errorf("Expand = %q, %v, %v", name, ok, err)
	}
}

func TestMarkParseRoundTrip(t *testing.T) {
	for _, marker := range []string{UserMarker, ReattachMarker} {
		name, loaded, ok := ParseBlock(MarkBlock(marker, "x", "body\n]\n\nmore"))
		if !ok || name != "x" || loaded != "body\n]\n\nmore" {
			t.Errorf("%s: got %q, %q, %v", marker, name, loaded, ok)
		}
	}
	if got := MarkBlock(UserMarker, "x", "body"); got != "[Skill loaded by user: x]\n\nbody" {
		t.Errorf("MarkBlock = %q", got)
	}
	if got := MarkBlock(ReattachMarker, "x", "body"); got != "[Skill re-attached after compaction: x]\n\nbody" {
		t.Errorf("MarkBlock = %q", got)
	}
	for _, text := range []string{"plain text", "[Skill loaded by user: Bad Name]\n\nbody", "[Skill loaded by user: x]"} {
		if _, _, ok := ParseBlock(text); ok {
			t.Errorf("ParseBlock(%q) ok", text)
		}
	}
}

func TestDescribe(t *testing.T) {
	proj, user := t.TempDir(), t.TempDir()
	writeSkill(t, proj, "a", skillFile("description: d"))
	udir := writeSkill(t, user, "b", skillFile("description: d"))
	writeSkill(t, user, "c", skillFile("name: c"))
	s := Scan(proj, user, []string{"a"})

	got := s.Describe(true)
	for _, part := range []string{
		"a  project",
		"disabled",
		"b  user  " + filepath.Join(resolved(t, udir), "SKILL.md") + "  listed",
		"no description, skipped",
		proj,
		user,
	} {
		if !strings.Contains(got, part) {
			t.Errorf("Describe() missing %q:\n%s", part, got)
		}
	}
	if got := s.Describe(false); got != "Skills are turned off" {
		t.Errorf("Describe(false) = %q", got)
	}
	var nilSet *Set
	if got := nilSet.Describe(false); got != "Skills are turned off" {
		t.Errorf("nil Describe(false) = %q", got)
	}
}

func TestDescribe_LeftOut(t *testing.T) {
	proj := t.TempDir()
	for i := range 30 {
		writeSkill(t, proj, fmt.Sprintf("s%02d", i), skillFile("description: "+strings.Repeat("x", 300)))
	}
	if got := Scan(proj, "", nil).Describe(true); !strings.Contains(got, "s29  project") || !strings.Contains(got, "left out (list size cap)") {
		t.Errorf("Describe() =\n%s", got)
	}
}

func TestDescribe_NoneFound(t *testing.T) {
	proj := t.TempDir()
	if got := Scan(proj, "", nil).Describe(true); !strings.Contains(got, "No skills found") {
		t.Errorf("Describe() =\n%s", got)
	}
}
