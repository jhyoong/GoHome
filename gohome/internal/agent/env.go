package agent

import "runtime"

// EnvBlock holds only values that stay fixed for the whole session, so prompt
// caching keeps working (ADR-012).
func EnvBlock(cwd string) string {
	shell := "/bin/sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	return "Working directory: " + cwd + " (shell commands already run here; do not cd to it)\nPlatform: " + runtime.GOOS + "\nShell: " + shell
}
