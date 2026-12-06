package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// realPath resolves symlinks so paths compare equal to what the shell
// reports (macOS temp folders live under a /var symlink).
func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// dirFixture returns a project folder with a "sub" folder, and a session
// context whose project is that folder.
func dirFixture(t *testing.T) (project, sub string, sess *fakeSession, ctx context.Context) {
	t.Helper()
	project = realPath(t, t.TempDir())
	sub = filepath.Join(project, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	sess = newFakeSession(project)
	return project, sub, sess, WithSession(context.Background(), sess)
}

func runShell(t *testing.T, ctx context.Context, tool ShellTool, input map[string]any) Result {
	t.Helper()
	raw, _ := json.Marshal(input)
	res, err := tool.Execute(ctx, raw, NullSink{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return res
}

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix shell command")
	}
}

func TestShellDir_CarriesOver(t *testing.T) {
	skipOnWindows(t)
	project, sub, sess, ctx := dirFixture(t)

	res := runShell(t, ctx, ShellTool{}, map[string]any{"command": "cd sub"})
	want := "Working directory: " + sub + " (was " + project + ")"
	if !strings.Contains(res.Content, want) {
		t.Errorf("content = %q, want notice %q", res.Content, want)
	}
	if sess.Dir() != sub {
		t.Errorf("Dir = %q, want %q", sess.Dir(), sub)
	}

	res = runShell(t, ctx, ShellTool{}, map[string]any{"command": "pwd -P"})
	if !strings.Contains(res.Content, sub+"\n") {
		t.Errorf("next call did not start in sub: %q", res.Content)
	}
	if strings.Contains(res.Content, "Working directory") {
		t.Errorf("notice without a change: %q", res.Content)
	}

	res = runShell(t, ctx, ShellTool{}, map[string]any{"command": "cd .."})
	want = "Working directory: " + project + " (was " + sub + ")"
	if !strings.Contains(res.Content, want) || sess.Dir() != project {
		t.Errorf("back to project: content %q, Dir %q", res.Content, sess.Dir())
	}
}

func TestShellDir_ExitKeepsCodeAndDir(t *testing.T) {
	skipOnWindows(t)
	_, sub, sess, ctx := dirFixture(t)
	res := runShell(t, ctx, ShellTool{}, map[string]any{"command": "cd sub && exit 3"})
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
	res := runShell(t, ctx, ShellTool{}, map[string]any{"command": "cd sub && sleep 10", "timeout_ms": 200})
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

	res := runShell(t, ctx, ShellTool{}, map[string]any{"command": "cd " + outside})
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

	res := runShell(t, ctx, ShellTool{AllowCdOutsideProject: true}, map[string]any{"command": "cd " + outside})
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
	res := runShell(t, ctx, ShellTool{}, map[string]any{"command": "pwd -P"})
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
	res := runShell(t, context.Background(), ShellTool{}, map[string]any{"command": "cd /"})
	if res.Content != "[exit code 0]\n" {
		t.Errorf("content = %q, want %q", res.Content, "[exit code 0]\n")
	}
}

func TestShellDir_Windows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell only")
	}
	_, sub, sess, ctx := dirFixture(t)
	res := runShell(t, ctx, ShellTool{}, map[string]any{"command": "Set-Location sub; exit 3"})
	if !strings.HasPrefix(res.Content, "[exit code 3]") {
		t.Errorf("content = %q, want exit 3", res.Content)
	}
	if !strings.EqualFold(realPath(t, sess.Dir()), sub) {
		t.Errorf("Dir = %q, want %q", sess.Dir(), sub)
	}
	res = runShell(t, ctx, ShellTool{}, map[string]any{"command": "Write-Output 'ok'"})
	if !strings.HasPrefix(res.Content, "[exit code 0]") {
		t.Errorf("content = %q, want exit 0", res.Content)
	}
	if !strings.EqualFold(realPath(t, sess.Dir()), sub) {
		t.Errorf("Dir after second call = %q, want %q", sess.Dir(), sub)
	}
}

// A project reached through a symlink (macOS /tmp is /private/tmp) keeps its
// plain path: the notice and the stored folder are the project path plus the
// relative part (follow-up 113).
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
	sess := newFakeSession(project)
	ctx := WithSession(context.Background(), sess)

	res := runShell(t, ctx, ShellTool{}, map[string]any{"command": "cd sub"})
	sub := filepath.Join(project, "sub")
	want := "Working directory: " + sub + " (was " + project + ")"
	if !strings.Contains(res.Content, want) {
		t.Errorf("content = %q, want notice %q", res.Content, want)
	}
	if sess.Dir() != sub {
		t.Errorf("Dir = %q, want %q", sess.Dir(), sub)
	}
}
