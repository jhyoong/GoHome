package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const pwdFileEnv = "GOHOME_PWD_FILE"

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

func realDir(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return filepath.Clean(dir)
}

func withinDir(base, p string) (rel string, ok bool) {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return "", false
	}
	return rel, rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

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
	if endReal == projectReal {
		sess.SetDir(project)
		return fmt.Sprintf("Working directory: %s (was %s)", project, old)
	}
	rel, inside := withinDir(projectReal, endReal)
	if !inside && !s.AllowCdOutsideProject {
		sess.SetDir(project)
		return outsideNotice(project, endReal)
	}
	dir := endReal
	if inside {
		dir = filepath.Join(project, rel)
	}
	sess.SetDir(dir)
	return fmt.Sprintf("Working directory: %s (was %s)", dir, old)
}

func appendNotice(content, notice string) string {
	if notice == "" {
		return content
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content + notice + "\n"
}

func ResetOutsideDir(sess SessionState) string {
	dir, project := sess.Dir(), sess.CWD()
	if dir == project || insideProject(project, dir) {
		return ""
	}
	sess.SetDir(project)
	return outsideNotice(project, dir)
}

func insideProject(project, dir string) bool {
	if _, err := os.Stat(dir); err == nil {
		project, dir = realDir(project), realDir(dir)
	}
	_, inside := withinDir(project, dir)
	return inside
}

func outsideNotice(project, dir string) string {
	return fmt.Sprintf("Working directory reset to %s: %s is outside the project", project, dir)
}
