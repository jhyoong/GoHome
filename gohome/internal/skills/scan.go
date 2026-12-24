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

// fileName is the file that makes a folder a skill.
const fileName = "SKILL.md"

// nameRule is the Agent Skills naming rule: lowercase letters, digits and
// single hyphens, no hyphen at the start or end.
var nameRule = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidName reports whether name follows the Agent Skills naming rule and
// has at most MaxNameChars characters.
func ValidName(name string) bool {
	return len(name) <= MaxNameChars && nameRule.MatchString(name)
}

// Scan finds the skills in projectDir and userDir, each holding one folder
// per skill. An empty or missing folder is not an error. A project skill
// hides a user skill with the same name. Skills named in disabled are kept
// with Disabled set.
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

// found is a skill from scanDir with its SKILL.md path as found, for
// warnings. skill.Path is the resolved path.
type found struct {
	skill Skill
	shown string
}

// scanDir returns the skills in the folders of dir, in folder name order, the
// real folders before the symlinks: an alias must not hide the folder it points
// to. A folder whose resolved path is in seen is skipped; new ones are added.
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
		if fi, err := os.Stat(filepath.Join(folder, fileName)); err != nil || !fi.Mode().IsRegular() {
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
			out = append(out, found{skill: sk, shown: filepath.Join(folder, fileName)})
		}
	}
	return out
}

// parse reads the SKILL.md in real (the resolved folder). folder is the path
// as found, used in warnings; folderName is its last element.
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

// printable returns s when every character in it can be shown as is, and s
// quoted otherwise. Paths come from the file system, and a folder name in a
// cloned repo can hold terminal escape codes.
func printable(s string) string {
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	return s
}

// frontmatter returns the text between the opening --- on line 1 and the
// next --- line. ok is false when either is missing.
func frontmatter(data string) (front string, ok bool) {
	front, _, ok = splitFrontmatter(data)
	return front, ok
}

// splitFrontmatter returns the frontmatter and the text after it. ok is false
// when there is none. A UTF-8 BOM at the start and white space at the end of a
// --- line are allowed.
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

// cleanDescription drops control and bidi characters, collapses runs of
// white space to one space and cuts the result at MaxDescriptionChars.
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

// isBidiControl reports whether r is a bidi control character. It matches
// tools.IsBidiControl, which this package cannot import.
func isBidiControl(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}
