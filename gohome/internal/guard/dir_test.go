package guard

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tools/toolstest"
)

func TestIsConfigWriteRelativeToShellDir(t *testing.T) {
	proj, home := configDirs(t)
	dirs := resolvedDirs(t, proj, home)
	ctx := tools.WithSession(context.Background(), toolstest.NewSession(proj, home))
	if !isConfigWrite(ctx, dirs, "write", pathInput(filepath.Join(".gohome", "settings.json"))) {
		t.Error("relative path after cd into home: want config write")
	}
	ctx = tools.WithSession(context.Background(), toolstest.NewSession(proj, filepath.Join(proj, "sub")))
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
		ctx := tools.WithSession(context.Background(), toolstest.NewSession(proj, tc.dir))
		if _, err := g.Check(ctx, "s", "shell", shellInput("ls")); err != nil {
			t.Fatal(err)
		}
		if fe.lastReq.Dir != tc.want {
			t.Errorf("dir %q: ApprovalRequest.Dir = %q, want %q", tc.dir, fe.lastReq.Dir, tc.want)
		}
	}
}
