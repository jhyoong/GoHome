package tools

import (
	"context"
	"encoding/json"
	"runtime"
	"testing"
)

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

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix shell command")
	}
}
