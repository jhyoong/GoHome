// Package toolstest makes sessions for tool tests.
package toolstest

import "github.com/jhyoong/GoHome/gohome/internal/session"

type Session = session.Session

func NewSession(cwd, dir string) *Session {
	s := session.NewSession("test", cwd, "", "")
	s.SetDir(dir)
	return s
}
