// Package skills finds and loads Agent Skills.
package skills

import (
	"errors"
	"fmt"
	"io"
	"os"
)

type Source string

const (
	SourceProject Source = "project"
	SourceUser    Source = "user"
)

const (
	MaxNameChars        = 64
	MaxDescriptionChars = 1024
)

type Skill struct {
	Name        string
	Description string
	Dir         string
	Path        string
	Source      Source
	Disabled    bool
	Listed      bool
}

type Set struct {
	Skills   []Skill
	Warnings []string
	Paths    []string

	list                string
	projectDir, userDir string
}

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

var errTooLarge = errors.New("too large")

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
