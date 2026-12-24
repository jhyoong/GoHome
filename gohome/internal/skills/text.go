package skills

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	MaxListChars = 8000
	MaxBodyBytes = 100 * 1024
	MaxFileList  = 20

	UserMarker     = "[Skill loaded by user: "
	ReattachMarker = "[Skill re-attached after compaction: "
)

const listIntro = "Skills hold instructions for specific kinds of tasks. When a task matches a skill's description, call the skill tool with the skill's name before you start, and follow the instructions it returns. If a skill's text is already in the conversation, follow it without loading it again."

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

func (s *Set) ListText() string {
	if s == nil {
		return ""
	}
	return s.list
}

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
	data, err := readSkillFile(sk.Path)
	if errors.Is(err, errTooLarge) {
		return "", fmt.Errorf("skill %s: %s is %s", name, printable(sk.Path), err.Error())
	}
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

func body(data string) string {
	if _, rest, ok := splitFrontmatter(data); ok {
		return rest
	}
	return data
}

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

func LoadedNotice(name string) string { return "Loaded skill: " + name }

func MarkBlock(marker, name, loaded string) string {
	return marker + name + "]\n\n" + loaded
}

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
