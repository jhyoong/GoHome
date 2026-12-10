package tools

import (
	"context"
	"encoding/json"
	"runtime"
	"testing"
)

// runTool marshals input, runs tool with ctx and fails the test on a
// marshal or Execute error. Tool-level failures come back in Result.
func runTool(t *testing.T, ctx context.Context, tool Tool, input any) Result {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal input: %v", err)
	}
	res, err := tool.Execute(ctx, raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return res
}

// skipOnWindows skips tests that need a unix shell.
func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix shell command")
	}
}
