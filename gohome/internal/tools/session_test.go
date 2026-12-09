package tools

// fakeSession is a test implementation of SessionState.
type fakeSession struct {
	read map[string]bool
	cwd  string
	dir  string
}

func newFakeSession(cwd string) *fakeSession {
	return &fakeSession{read: make(map[string]bool), cwd: cwd}
}

func (s *fakeSession) MarkRead(path string)     { s.read[path] = true }
func (s *fakeSession) HasRead(path string) bool { return s.read[path] }
func (s *fakeSession) CWD() string              { return s.cwd }
func (s *fakeSession) SetDir(dir string)        { s.dir = dir }
func (s *fakeSession) Dir() string {
	if s.dir == "" {
		return s.cwd
	}
	return s.dir
}
