package guard

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// dirSession is a tools.SessionState with a fixed project and shell folder.
type dirSession struct{ cwd, dir string }

func (s *dirSession) MarkRead(string)     {}
func (s *dirSession) HasRead(string) bool { return false }
func (s *dirSession) CWD() string         { return s.cwd }
func (s *dirSession) Dir() string         { return s.dir }
func (s *dirSession) SetDir(dir string)   { s.dir = dir }

func TestIsConfigWriteRelativeToShellDir(t *testing.T) {
	proj, home := configDirs(t)
	dirs := resolvedDirs(t, proj, home)
	ctx := tools.WithSession(context.Background(), &dirSession{cwd: proj, dir: home})
	if !isConfigWrite(ctx, dirs, "write", pathInput(filepath.Join(".gohome", "settings.json"))) {
		t.Error("relative path after cd into home: want config write")
	}
	ctx = tools.WithSession(context.Background(), &dirSession{cwd: proj, dir: filepath.Join(proj, "sub")})
	if isConfigWrite(ctx, dirs, "write", pathInput(filepath.Join(".gohome", "settings.json"))) {
		t.Error("relative path inside sub: want no config write")
	}
}

func TestCheckApprovalDir(t *testing.T) {
	proj := t.TempDir()
	sub := filepath.Join(proj, "sub")
	for _, tc := range []struct{ dir, want string }{{proj, ""}, {sub, sub}} {
		fe := &fakeFrontend{response: ApprovalDecision{Outcome: AllowOnce}}
		g := NewGuard(emptyWhitelist(t), fe, nil)
		ctx := tools.WithSession(context.Background(), &dirSession{cwd: proj, dir: tc.dir})
		if _, err := g.Check(ctx, "s", "shell", shellInput("ls")); err != nil {
			t.Fatal(err)
		}
		if fe.lastReq.Dir != tc.want {
			t.Errorf("dir %q: ApprovalRequest.Dir = %q, want %q", tc.dir, fe.lastReq.Dir, tc.want)
		}
	}
}
