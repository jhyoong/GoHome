// Package skills finds Agent Skills (a folder holding a SKILL.md file) in the
// project and user .agents/skills folders, and renders the texts the rest of
// gohome needs: the system prompt list, the skill tool output, the /skills
// view and the markers of skill text inside a session history.
package skills

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// Source says which folder a skill was found in.
type Source string

const (
	SourceProject Source = "project"
	SourceUser    Source = "user"
)

// Limits from the Agent Skills standard.
const (
	MaxNameChars        = 64
	MaxDescriptionChars = 1024
)

// Skill is one skill found by Scan.
type Skill struct {
	Name        string
	Description string // cleaned and cut at MaxDescriptionChars
	Dir         string // absolute, symlink-resolved skill folder
	Path        string // Dir + "/SKILL.md"
	Source      Source
	Disabled    bool // named in skills.disabled
	Listed      bool // in the system prompt list; false when disabled or over the size cap
}

// Set is the result of one scan. A nil *Set has no skills; every method is
// nil-safe.
type Set struct {
	Skills   []Skill  // sorted by Name; includes disabled skills
	Warnings []string // one line each, naming the file and the reason

	list                string // the system prompt section, built by buildList
	projectDir, userDir string // the folders scanned, for Describe
}

// Get returns the skill named name, when it was found and is not disabled.
func (s *Set) Get(name string) (Skill, bool) {
	if s == nil {
		return Skill{}, false
	}
	for _, sk := range s.Skills {
		if sk.Name == name && !sk.Disabled {
			return sk, true
		}
	}
	return Skill{}, false
}

// Enabled returns the skills that are not disabled, sorted by name.
func (s *Set) Enabled() []Skill {
	if s == nil {
		return nil
	}
	var out []Skill
	for _, sk := range s.Skills {
		if !sk.Disabled {
			out = append(out, sk)
		}
	}
	return out
}

// errTooLarge is wrapped by readSkillFile for a file over MaxBodyBytes.
var errTooLarge = errors.New("too large")

// readSkillFile reads the SKILL.md at path. It refuses a file that is not a
// regular file (a FIFO or a device would block or never end) and a file over
// MaxBodyBytes, and never reads more than MaxBodyBytes+1 bytes.
func readSkillFile(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if fi.Size() > MaxBodyBytes {
		return nil, fmt.Errorf("%w (%d bytes, the limit is %d)", errTooLarge, fi.Size(), MaxBodyBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBodyBytes {
		return nil, fmt.Errorf("%w (over %d bytes)", errTooLarge, MaxBodyBytes)
	}
	return data, nil
}
