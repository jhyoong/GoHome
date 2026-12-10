package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWrite_NewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "newfile.txt")

	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": path, "content": "hello world"})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read written file: %v", err)
	}
	if string(got) != "hello world" {
		t.Errorf("got %q, want %q", string(got), "hello world")
	}
}

func TestWrite_OverwriteExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.txt")
	_ = os.WriteFile(path, []byte("old content"), 0644)

	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": path, "content": "new content"})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read file: %v", err)
	}
	if string(got) != "new content" {
		t.Errorf("got %q, want %q", string(got), "new content")
	}
}

func TestWrite_MissingParentDir(t *testing.T) {
	path := "/nonexistent/deep/path/file.txt"
	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": path, "content": "anything"})
	if !res.IsError {
		t.Fatal("expected IsError when parent directory does not exist")
	}
	if res.Content == "" {
		t.Error("expected non-empty error message")
	}
}
