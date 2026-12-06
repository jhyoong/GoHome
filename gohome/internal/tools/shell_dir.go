package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// pwdFileEnv names the env var that holds the file the shell writes its
// final folder to.
const pwdFileEnv = "GOHOME_PWD_FILE"

// trackDir wraps script so the shell writes its final folder to the file
// named in pwdFileEnv. On Unix an EXIT trap runs on normal end, on exit and
// on failure. On Windows a finally block does the same, and the exit code is
// kept: exit N inside the script still exits with N.
func trackDir(script string) string {
	if runtime.GOOS == "windows" {
		return "$__gohome_ok = $false\n" +
			"try {\n" + script + "\n$__gohome_ok = $?\n} finally {\n" +
			"try { [IO.File]::WriteAllText($env:" + pwdFileEnv + ", (Get-Location).ProviderPath) } catch {}\n" +
			"}\n" +
			"if (-not $__gohome_ok) { if ($LASTEXITCODE) { exit $LASTEXITCODE }; exit 1 }\n"
	}
	return "trap 'pwd -P > \"$" + pwdFileEnv + "\"' EXIT\n" + script
}

// realDir resolves symlinks in dir. If that fails, dir is returned cleaned.
func realDir(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return filepath.Clean(dir)
}

// withinDir reports whether p is base or inside it. Both must be resolved.
func withinDir(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// startDir returns the folder the next call runs in. If the session folder
// no longer exists, the session goes back to the project folder and a
// notice says so.
func startDir(sess SessionState) (dir, notice string) {
	dir = sess.Dir()
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir, ""
	}
	project := sess.CWD()
	if dir == project {
		return dir, ""
	}
	sess.SetDir(project)
	return project, fmt.Sprintf("Working directory reset to %s: %s no longer exists", project, dir)
}

// updateDir reads the folder the shell ended in from pwdFile and stores it
// in the session. It returns a notice when the folder changed or was reset,
// and "" otherwise. A missing or empty file (the shell was killed or
// replaced) leaves the folder unchanged.
func (s ShellTool) updateDir(sess SessionState, pwdFile string) string {
	data, err := os.ReadFile(pwdFile)
	if err != nil {
		return ""
	}
	end := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if end == "" {
		return ""
	}
	old, project := sess.Dir(), sess.CWD()
	endReal, projectReal := realDir(end), realDir(project)
	if endReal == realDir(old) {
		return ""
	}
	switch {
	case endReal == projectReal:
		sess.SetDir(project)
		return fmt.Sprintf("Working directory: %s (was %s)", project, old)
	case !s.AllowCdOutsideProject && !withinDir(projectReal, endReal):
		sess.SetDir(project)
		return fmt.Sprintf("Working directory reset to %s: %s is outside the project", project, endReal)
	}
	dir := projectPath(project, projectReal, endReal)
	sess.SetDir(dir)
	return fmt.Sprintf("Working directory: %s (was %s)", dir, old)
}

// projectPath returns real as the project path plus the relative part when
// real is inside the project, so paths keep the form the user knows (on
// macOS /tmp/x/sub, not /private/tmp/x/sub). Otherwise it returns real.
func projectPath(project, projectReal, real string) string {
	if !withinDir(projectReal, real) {
		return real
	}
	rel, err := filepath.Rel(projectReal, real)
	if err != nil {
		return real
	}
	return filepath.Join(project, rel)
}

// appendNotice adds notice on its own line at the end of content.
func appendNotice(content, notice string) string {
	if notice == "" {
		return content
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content + notice + "\n"
}
