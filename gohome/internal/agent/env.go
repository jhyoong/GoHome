package agent

import "runtime"

// EnvBlock returns the environment block appended to the system prompt.
// It holds only values that stay fixed for the whole session, so the
// prompt prefix stays the same on every turn.
func EnvBlock(cwd string) string {
	shell := "/bin/sh"
	if runtime.GOOS == "windows" {
		shell = "PowerShell"
	}
	return "Working directory: " + cwd + "\nPlatform: " + runtime.GOOS + "\nShell: " + shell
}
