package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

const fileName = "SKILL.md"

var nameRule = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func ValidName(name string) bool {
	return len(name) <= MaxNameChars && nameRule.MatchString(name)
}

func Scan(projectDir, userDir string, disabled []string) *Set {
	s := &Set{projectDir: projectDir, userDir: userDir}
	seenDir := map[string]bool{}
	byName := map[string]Source{}
	for _, src := range []struct {
		dir    string
		source Source
	}{{projectDir, SourceProject}, {userDir, SourceUser}} {
		if src.dir == "" {
			continue
		}
		for _, f := range s.scanDir(src.dir, src.source, seenDir) {
			sk := f.skill
			if other, ok := byName[sk.Name]; ok {
				which := "a"
				if other == src.source {
					which = "another"
				}
				s.warn(f.shown, which+" "+string(other)+" skill has the same name, skipped")
				continue
			}
			byName[sk.Name] = src.source
			sk.Disabled = slices.Contains(disabled, sk.Name)
			s.Skills = append(s.Skills, sk)
		}
	}
	slices.SortFunc(s.Skills, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	s.buildList()
	return s
}

type found struct {
	skill Skill
	shown string
}

func (s *Set) scanDir(dir string, source Source, seen map[string]bool) []found {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.Warnings = append(s.Warnings, "skills folder "+printable(dir)+": "+printable(err.Error()))
		}
		return nil
	}
	slices.SortStableFunc(entries, func(a, b os.DirEntry) int {
		return int(a.Type()&os.ModeSymlink) - int(b.Type()&os.ModeSymlink)
	})
	var out []found
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		folder := filepath.Join(dir, e.Name())
		file := filepath.Join(folder, fileName)
		if fi, err := os.Stat(file); err != nil || !fi.Mode().IsRegular() {
			s.warnUnusable(folder, file)
			continue
		}
		abs, err := filepath.Abs(folder)
		if err != nil {
			continue
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		if seen[real] {
			continue
		}
		seen[real] = true
		if sk, ok := s.parse(folder, real, e.Name(), source); ok {
			out = append(out, found{skill: sk, shown: file})
		}
	}
	return out
}

func (s *Set) warnUnusable(folder, file string) {
	for _, path := range []string{folder, file} {
		if _, err := os.Lstat(path); err != nil {
			return
		}
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			s.warn(path, "broken symlink, skipped")
			return
		} else if err != nil {
			s.warn(path, fmt.Sprintf("cannot read: %v, skipped", err))
			return
		}
	}
	s.warn(file, "not a regular file, skipped")
}

func (s *Set) parse(folder, real, folderName string, source Source) (Skill, bool) {
	shown := filepath.Join(folder, fileName)
	data, err := readSkillFile(filepath.Join(real, fileName))
	if err != nil {
		if errors.Is(err, errTooLarge) {
			s.warn(shown, err.Error()+", skipped")
		} else {
			s.warn(shown, fmt.Sprintf("cannot read: %v", err))
		}
		return Skill{}, false
	}
	front, ok := frontmatter(string(data))
	if !ok {
		s.warn(shown, "no frontmatter (the file must start with a --- line and close it with another), skipped")
		return Skill{}, false
	}
	var meta struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
		s.warn(shown, fmt.Sprintf("frontmatter does not parse: %v, skipped", err))
		return Skill{}, false
	}
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		name = folderName
	}
	if !ValidName(name) {
		s.warn(shown, fmt.Sprintf("name %q breaks the naming rule (1 to %d lowercase letters, digits and single hyphens), skipped", name, MaxNameChars))
		return Skill{}, false
	}
	desc := cleanDescription(meta.Description)
	if desc == "" {
		s.warn(shown, "no description, skipped")
		return Skill{}, false
	}
	if name != folderName {
		s.warn(shown, fmt.Sprintf("name %q differs from the folder name %q", name, folderName))
	}
	return Skill{
		Name:        name,
		Description: desc,
		Dir:         real,
		Path:        filepath.Join(real, fileName),
		Source:      source,
	}, true
}

func (s *Set) warn(path, reason string) {
	s.Warnings = append(s.Warnings, "skill "+printable(path)+": "+printable(reason))
}

func printable(s string) string {
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	return s
}

func frontmatter(data string) (front string, ok bool) {
	front, _, ok = splitFrontmatter(data)
	return front, ok
}

func splitFrontmatter(data string) (front, rest string, ok bool) {
	lines := strings.SplitAfter(strings.TrimPrefix(data, "\ufeff"), "\n")
	if !isFence(lines[0]) {
		return "", "", false
	}
	for i := 1; i < len(lines); i++ {
		if isFence(lines[i]) {
			return strings.Join(lines[1:i], ""), strings.Join(lines[i+1:], ""), true
		}
	}
	return "", "", false
}

func isFence(line string) bool {
	return strings.TrimRight(line, " \t\r\n") == "---"
}

func cleanDescription(d string) string {
	var b strings.Builder
	space := false
	for _, r := range d {
		switch {
		case unicode.IsSpace(r):
			space = true
		case unicode.IsControl(r) || isBidiControl(r):
		default:
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		}
	}
	out := []rune(b.String())
	if len(out) > MaxDescriptionChars {
		out = out[:MaxDescriptionChars]
	}
	return strings.TrimSpace(string(out))
}

func isBidiControl(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}
