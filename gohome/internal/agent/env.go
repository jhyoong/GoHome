package agent

import "runtime"

// EnvBlock returns the environment block appended to the system prompt.
// It holds only values that stay fixed for the whole session, so the
// prompt prefix stays the same on every turn. Without the note after the
// path, live tests showed models copying it into "cd <path> && ..." on most
// commands (docs/reviews/2026-12-06-fix-shell-cd-env-live-test.md).
func EnvBlock(cwd string) string {
	shell := "/bin/sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	return "Working directory: " + cwd + " (shell commands already run here; do not cd to it)\nPlatform: " + runtime.GOOS + "\nShell: " + shell
}
