// Package toolstest holds a fake tools.SessionState for tests. It does not
// import tools, so tests inside package tools can use it too.
package toolstest

// Session is an in-memory tools.SessionState.
type Session struct {
	read     map[string]bool
	cwd, dir string
	imageDir string
}

// NewSession returns a session with project folder cwd and shell folder dir.
// While dir is empty, Dir returns cwd.
func NewSession(cwd, dir string) *Session {
	return &Session{read: make(map[string]bool), cwd: cwd, dir: dir}
}

func (s *Session) MarkRead(path string)     { s.read[path] = true }
func (s *Session) HasRead(path string) bool { return s.read[path] }
func (s *Session) CWD() string              { return s.cwd }
func (s *Session) SetDir(dir string)        { s.dir = dir }
func (s *Session) Dir() string {
	if s.dir == "" {
		return s.cwd
	}
	return s.dir
}

// ImageDir returns the folder set by SetImageDir.
func (s *Session) ImageDir() string { return s.imageDir }

// SetImageDir sets the image folder returned by ImageDir.
func (s *Session) SetImageDir(dir string) { s.imageDir = dir }
