// Package toolstest fakes session state for tests.
package toolstest

import (
	"os"
	"time"
)

type Session struct {
	read     map[string]stamp
	cwd, dir string
	imageDir string
}

func NewSession(cwd, dir string) *Session {
	return &Session{read: make(map[string]stamp), cwd: cwd, dir: dir}
}

type stamp struct {
	modTime time.Time
	size    int64
}

func stampOf(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{info.ModTime(), info.Size()}
}

func (s *Session) MarkRead(path string) { s.read[path] = stampOf(path) }
func (s *Session) CWD() string          { return s.cwd }
func (s *Session) SetDir(dir string)    { s.dir = dir }

func (s *Session) HasRead(path string) bool {
	_, ok := s.read[path]
	return ok
}

func (s *Session) ChangedSinceRead(path string) bool {
	was, ok := s.read[path]
	if !ok {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	now := stamp{info.ModTime(), info.Size()}
	return !now.modTime.Equal(was.modTime) || now.size != was.size
}
func (s *Session) Dir() string {
	if s.dir == "" {
		return s.cwd
	}
	return s.dir
}

func (s *Session) ImageDir() string { return s.imageDir }

func (s *Session) SetImageDir(dir string) { s.imageDir = dir }
