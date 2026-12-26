package agent

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

type dirCase struct {
	name     string
	allow    bool
	wantDirs []string
}

func dirCases(outside string) []dirCase {
	return []dirCase{
		{"setting off", false, []string{""}},
		{"setting on", true, []string{outside}},
	}
}

func recordDirs(dirs *[]string) func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	return func(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		*dirs = append(*dirs, req.Dir)
		return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
	}
}

func checkDirs(t *testing.T, tc dirCase, dirs, notices []string) {
	t.Helper()
	if !slices.Equal(dirs, tc.wantDirs) {
		t.Errorf("calls were asked for in %q, want %q", dirs, tc.wantDirs)
	}
	told := slices.ContainsFunc(notices, func(n string) bool { return strings.Contains(n, "is outside the project") })
	if told == tc.allow {
		t.Errorf("notices = %q, want a reset notice: %v", notices, !tc.allow)
	}
}

func TestResumeParked_DirOutsideProject(t *testing.T) {
	outside := t.TempDir()
	for _, tc := range dirCases(outside) {
		t.Run(tc.name, func(t *testing.T) {
			r := newParkRig(t)
			r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1"))

			p := r.start(&approver{}, textTurns("done")...)
			p.sess.SetDir(outside)
			p.a.AllowCdOutsideProject = tc.allow
			var dirs []string
			p.fe.approvalFunc = recordDirs(&dirs)
			p.resume(t)
			checkDirs(t, tc, dirs, p.fe.notices())
		})
	}
}

func TestSpawnResume_DirOutsideProject(t *testing.T) {
	home := t.TempDir()
	outside := filepath.Dir(home)
	for _, tc := range dirCases(outside) {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: slices.Concat(
				[][]common.StreamEvent{toolTurn("", "cd:c1")}, textTurns("one"),
				[][]common.StreamEvent{toolTurn("", "cd:c2")}, textTurns("two"),
			)}
			a, _ := spawnParentWithWriter(t, t.TempDir(), client)
			sess := session.NewSession("parent-sess", home, "model", "anthropic")
			a.State = NewSessionState(sess, a.State.Writer(), client)
			a.Tools.Register(cdTool{Sub: ".."})
			var dirs []string
			fe := &fakeRecorder{approvalFunc: recordDirs(&dirs)}
			a.Frontend, a.Guard = fe, askGuard(t, fe)

			a.AllowCdOutsideProject = true
			if _, _, err := a.Spawn(context.Background(), "first", "", ""); err != nil {
				t.Fatal(err)
			}
			dirs = nil
			a.AllowCdOutsideProject = tc.allow
			if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
				t.Fatal(err)
			}
			checkDirs(t, tc, dirs, fe.notices())
		})
	}
}
