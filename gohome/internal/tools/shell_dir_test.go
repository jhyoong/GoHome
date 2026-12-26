package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tools/toolstest"
)

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func dirFixture(t *testing.T) (project, sub string, sess *toolstest.Session, ctx context.Context) {
	t.Helper()
	project = realPath(t, t.TempDir())
	sub = filepath.Join(project, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	sess = toolstest.NewSession(project, "")
	return project, sub, sess, WithSession(context.Background(), sess)
}

func TestShellDir_CarriesOver(t *testing.T) {
	skipOnWindows(t)
	project, sub, sess, ctx := dirFixture(t)

	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "cd sub"})
	want := "Working directory: " + sub + " (was " + project + ")"
	if !strings.Contains(res.Content, want) {
		t.Errorf("content = %q, want notice %q", res.Content, want)
	}
	if sess.Dir() != sub {
		t.Errorf("Dir = %q, want %q", sess.Dir(), sub)
	}

	res = runTool(t, ctx, &ShellTool{}, map[string]any{"command": "pwd -P"})
	if !strings.Contains(res.Content, sub+"\n") {
		t.Errorf("next call did not start in sub: %q", res.Content)
	}
	if strings.Contains(res.Content, "Working directory") {
		t.Errorf("notice without a change: %q", res.Content)
	}

	res = runTool(t, ctx, &ShellTool{}, map[string]any{"command": "cd .."})
	want = "Working directory: " + project + " (was " + sub + ")"
	if !strings.Contains(res.Content, want) || sess.Dir() != project {
		t.Errorf("back to project: content %q, Dir %q", res.Content, sess.Dir())
	}
}

func TestShellDir_ExitKeepsCodeAndDir(t *testing.T) {
	skipOnWindows(t)
	_, sub, sess, ctx := dirFixture(t)
	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "cd sub && exit 3"})
	if !strings.HasPrefix(res.Content, "[exit code 3]\n") {
		t.Errorf("content = %q, want exit 3", res.Content)
	}
	if sess.Dir() != sub {
		t.Errorf("Dir = %q, want %q", sess.Dir(), sub)
	}
}

func TestShellDir_TimeoutKeepsDir(t *testing.T) {
	skipOnWindows(t)
	project, _, sess, ctx := dirFixture(t)
	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "cd sub && sleep 10", "timeout_ms": 200})
	if !res.IsError {
		t.Fatalf("expected timeout, got %q", res.Content)
	}
	if sess.Dir() != project {
		t.Errorf("Dir = %q, want %q", sess.Dir(), project)
	}
}

func TestShellDir_OutsideProjectResets(t *testing.T) {
	skipOnWindows(t)
	project, _, sess, ctx := dirFixture(t)
	outside := realPath(t, t.TempDir())
	sess.SetDir(filepath.Join(project, "sub"))

	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "cd " + outside})
	want := "Working directory reset to " + project + ": " + outside + " is outside the project"
	if !strings.Contains(res.Content, want) {
		t.Errorf("content = %q, want notice %q", res.Content, want)
	}
	if sess.Dir() != project {
		t.Errorf("Dir = %q, want %q", sess.Dir(), project)
	}
}

func TestShellDir_OutsideProjectAllowed(t *testing.T) {
	skipOnWindows(t)
	project, _, sess, ctx := dirFixture(t)
	outside := realPath(t, t.TempDir())

	res := runTool(t, ctx, &ShellTool{AllowCdOutsideProject: true}, map[string]any{"command": "cd " + outside})
	want := "Working directory: " + outside + " (was " + project + ")"
	if !strings.Contains(res.Content, want) {
		t.Errorf("content = %q, want notice %q", res.Content, want)
	}
	if sess.Dir() != outside {
		t.Errorf("Dir = %q, want %q", sess.Dir(), outside)
	}
}

func TestShellDir_MissingDirResets(t *testing.T) {
	skipOnWindows(t)
	project, sub, sess, ctx := dirFixture(t)
	sess.SetDir(sub)
	if err := os.Remove(sub); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "pwd -P"})
	want := "Working directory reset to " + project + ": " + sub + " no longer exists"
	if !strings.Contains(res.Content, want) {
		t.Errorf("content = %q, want notice %q", res.Content, want)
	}
	if !strings.Contains(res.Content, project+"\n") || sess.Dir() != project {
		t.Errorf("did not run in project: content %q, Dir %q", res.Content, sess.Dir())
	}
}

func TestShellDir_NoSessionNoTracking(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{"command": "cd /"})
	if res.Content != "[exit code 0]\n" {
		t.Errorf("content = %q, want %q", res.Content, "[exit code 0]\n")
	}
}

func TestShellDir_Windows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell only")
	}
	_, sub, sess, ctx := dirFixture(t)
	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "Set-Location sub; exit 3"})
	if !strings.HasPrefix(res.Content, "[exit code 3]") {
		t.Errorf("content = %q, want exit 3", res.Content)
	}
	if !strings.EqualFold(realPath(t, sess.Dir()), sub) {
		t.Errorf("Dir = %q, want %q", sess.Dir(), sub)
	}
	res = runTool(t, ctx, &ShellTool{}, map[string]any{"command": "Write-Output 'ok'"})
	if !strings.HasPrefix(res.Content, "[exit code 0]") {
		t.Errorf("content = %q, want exit 0", res.Content)
	}
	if !strings.EqualFold(realPath(t, sess.Dir()), sub) {
		t.Errorf("Dir after second call = %q, want %q", sess.Dir(), sub)
	}
}

func TestShellDir_SymlinkedProjectKeepsPlainPath(t *testing.T) {
	skipOnWindows(t)
	base := realPath(t, t.TempDir())
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(base, "link")
	if err := os.Symlink(real, project); err != nil {
		t.Fatal(err)
	}
	sess := toolstest.NewSession(project, "")
	ctx := WithSession(context.Background(), sess)

	res := runTool(t, ctx, &ShellTool{}, map[string]any{"command": "cd sub"})
	sub := filepath.Join(project, "sub")
	want := "Working directory: " + sub + " (was " + project + ")"
	if !strings.Contains(res.Content, want) {
		t.Errorf("content = %q, want notice %q", res.Content, want)
	}
	if sess.Dir() != sub {
		t.Errorf("Dir = %q, want %q", sess.Dir(), sub)
	}
}

func TestResetOutsideDir(t *testing.T) {
	skipOnWindows(t)
	base := realPath(t, t.TempDir())
	real, outside := filepath.Join(base, "real"), filepath.Join(base, "outside")
	link := filepath.Join(base, "link")
	for _, d := range []string{filepath.Join(real, "sub"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(real, "exit")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, project, dir string
		reset              bool
	}{
		{"project folder", real, "", false},
		{"subfolder", real, filepath.Join(real, "sub"), false},
		{"deleted subfolder", real, filepath.Join(real, "gone"), false},
		{"subfolder of a symlinked project", link, filepath.Join(link, "sub"), false},
		{"deleted subfolder of a symlinked project", link, filepath.Join(link, "gone"), false},
		{"outside", real, outside, true},
		{"deleted folder outside", real, filepath.Join(base, "gone"), true},
		{"symlink that leads outside", real, filepath.Join(real, "exit"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := toolstest.NewSession(tc.project, tc.dir)
			wantDir, wantNotice := sess.Dir(), ""
			if tc.reset {
				wantDir = tc.project
				wantNotice = "Working directory reset to " + tc.project + ": " + tc.dir + " is outside the project"
			}
			if got := ResetOutsideDir(sess); got != wantNotice {
				t.Errorf("notice = %q, want %q", got, wantNotice)
			}
			if sess.Dir() != wantDir {
				t.Errorf("Dir = %q, want %q", sess.Dir(), wantDir)
			}
		})
	}
}
