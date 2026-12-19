package skills

import (
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	// MaxListChars caps the <skill> entries of the system prompt list.
	MaxListChars = 8000
	// MaxBodyBytes is the largest SKILL.md the skill tool returns. It matches
	// the read tool's output limit.
	MaxBodyBytes = 100 * 1024
	// MaxFileList is the most file paths the skill tool lists.
	MaxFileList = 20

	// UserMarker starts the text block of a skill loaded with /<skill-name>.
	UserMarker = "[Skill loaded by user: "
	// ReattachMarker starts the text block of a skill re-attached after
	// compaction.
	ReattachMarker = "[Skill re-attached after compaction: "
)

// listIntro starts the skills section of the system prompt.
const listIntro = "Skills hold instructions for specific kinds of tasks. When a task matches a skill's description, call the skill tool with the skill's name before you start, and follow the instructions it returns."

// buildList builds the skills section, sets Listed on each skill and adds a
// warning naming the skills left out by MaxListChars. Scan calls it last.
func (s *Set) buildList() {
	var entries []string
	var leftOut []string
	size := 0
	full := false
	for i := range s.Skills {
		sk := &s.Skills[i]
		if sk.Disabled {
			continue
		}
		entry := "<skill><name>" + html.EscapeString(sk.Name) + "</name><description>" +
			html.EscapeString(sk.Description) + "</description></skill>"
		n := utf8.RuneCountInString(entry)
		if full || size+n > MaxListChars {
			full = true
			leftOut = append(leftOut, sk.Name)
			continue
		}
		size += n
		sk.Listed = true
		entries = append(entries, entry)
	}
	if len(leftOut) > 0 {
		s.Warnings = append(s.Warnings, fmt.Sprintf(
			"skills left out of the system prompt list (over %d characters): %s. They can still be loaded with the skill tool or /<skill-name>.",
			MaxListChars, strings.Join(leftOut, ", ")))
	}
	if len(entries) == 0 {
		return
	}
	s.list = listIntro + "\n\n<available_skills>\n" + strings.Join(entries, "\n") + "\n</available_skills>"
}

// ListText returns the skills section of the system prompt, or "" when no
// skill is listed.
func (s *Set) ListText() string {
	if s == nil {
		return ""
	}
	return s.list
}

// Load returns the skill tool output for an enabled skill. It reads SKILL.md
// again, so an edited body applies at once. The error text is meant for the
// model.
func (s *Set) Load(name string) (string, error) {
	sk, ok := s.Get(name)
	if !ok {
		var names []string
		for _, e := range s.Enabled() {
			names = append(names, e.Name)
		}
		if len(names) == 0 {
			return "", fmt.Errorf("unknown skill %q. No skills are available", name)
		}
		return "", fmt.Errorf("unknown skill %q. Available skills: %s", name, strings.Join(names, ", "))
	}
	fi, err := os.Stat(sk.Path)
	if err != nil {
		return "", fmt.Errorf("skill %s: cannot read SKILL.md: %s", name, printable(err.Error()))
	}
	if fi.Size() > MaxBodyBytes {
		return "", fmt.Errorf("skill %s: %s is too large (%d bytes, the limit is %d)", name, printable(sk.Path), fi.Size(), MaxBodyBytes)
	}
	data, err := os.ReadFile(sk.Path)
	if err != nil {
		return "", fmt.Errorf("skill %s: cannot read SKILL.md: %s", name, printable(err.Error()))
	}

	dir := html.EscapeString(sk.Dir)
	var b strings.Builder
	b.WriteString(`<skill name="` + html.EscapeString(sk.Name) + `" dir="` + dir + `">` + "\n")
	b.WriteString("Paths in this skill are relative to " + sk.Dir + ".\n\n")
	if files := listFiles(sk.Dir); len(files) > 0 {
		b.WriteString("Files in this skill:\n" + strings.Join(files, "\n") + "\n\n")
	}
	if text := strings.TrimRight(strings.TrimLeft(body(string(data)), "\r\n"), " \t\r\n"); text != "" {
		b.WriteString(text + "\n")
	}
	b.WriteString("</skill>")
	return b.String(), nil
}

// listFiles returns up to MaxFileList file paths in dir, relative to it, with
// forward slashes. Hidden files and folders and the top SKILL.md are left out.
func listFiles(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == dir {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == fileName {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		if len(out) == MaxFileList {
			return fs.SkipAll
		}
		return nil
	})
	return out
}

// body returns the text after the frontmatter, or all of data when it has
// none.
func body(data string) string {
	lines := strings.SplitAfter(data, "\n")
	if len(lines) == 0 || trimEOL(lines[0]) != "---" {
		return data
	}
	for i := 1; i < len(lines); i++ {
		if trimEOL(lines[i]) == "---" {
			return strings.Join(lines[i+1:], "")
		}
	}
	return data
}

// Expand reports whether the first word of text is "/<name>" for an enabled
// skill, and returns the skill's name and Load output. ok is false when the
// first word is not a skill command; err is set when it is but Load failed.
func (s *Set) Expand(text string) (name, loaded string, ok bool, err error) {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return "", "", false, nil
	}
	name = fields[0][1:]
	if _, found := s.Get(name); !found {
		return "", "", false, nil
	}
	loaded, err = s.Load(name)
	return name, loaded, true, err
}

// MarkBlock returns marker + name + "]", a blank line, then loaded.
func MarkBlock(marker, name, loaded string) string {
	return marker + name + "]\n\n" + loaded
}

// ParseBlock returns the name and loaded text of a block made by MarkBlock
// with either marker.
func ParseBlock(text string) (name, loaded string, ok bool) {
	for _, marker := range []string{UserMarker, ReattachMarker} {
		rest, found := strings.CutPrefix(text, marker)
		if !found {
			continue
		}
		name, loaded, found = strings.Cut(rest, "]\n\n")
		if !found || !ValidName(name) {
			return "", "", false
		}
		return name, loaded, true
	}
	return "", "", false
}

// Describe returns the /skills view. enabled is the skills.enabled setting.
func (s *Set) Describe(enabled bool) string {
	if !enabled || s == nil {
		return "Skills are turned off"
	}
	var b strings.Builder
	var folders []string
	if s.projectDir != "" {
		folders = append(folders, printable(s.projectDir)+" (project)")
	}
	if s.userDir != "" {
		folders = append(folders, printable(s.userDir)+" (user)")
	}
	b.WriteString("Folders: " + strings.Join(folders, ", ") + "\n\n")
	if len(s.Skills) == 0 {
		b.WriteString("No skills found.\n")
	}
	for _, sk := range s.Skills {
		state := "listed"
		switch {
		case sk.Disabled:
			state = "disabled"
		case !sk.Listed:
			state = "left out (list size cap)"
		}
		b.WriteString(sk.Name + "  " + string(sk.Source) + "  " + printable(sk.Path) + "  " + state + "\n")
	}
	if len(s.Warnings) > 0 {
		b.WriteString("\nWarnings:\n" + strings.Join(s.Warnings, "\n") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
