package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

func TestWrite_KeepsModeOfExistingFile(t *testing.T) {
	skipOnWindows(t)
	path := filepath.Join(t.TempDir(), "run.sh")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": path, "content": "new"})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("expected no leftover temp file, got %d entries", len(entries))
	}
}

func TestWrite_WritesThroughSymlink(t *testing.T) {
	skipOnWindows(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	link := filepath.Join(dir, "link.txt")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.txt", link); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": link, "content": "new"})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link is no longer a symlink: %v, %v", info, err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "new" {
		t.Errorf("target = %q, want %q", got, "new")
	}
}

func TestWrite_RefusesReadOnlyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ro.txt")
	if err := os.WriteFile(path, []byte("old"), 0o444); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": path, "content": "new"})
	if !res.IsError {
		t.Fatal("expected an error for a read-only file")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "old" {
		t.Errorf("read-only file changed: %q", got)
	}
}

func TestWrite_DanglingSymlinkCreatesTarget(t *testing.T) {
	skipOnWindows(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "new.txt")
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("new.txt", link); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": link, "content": "hi"})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link is no longer a symlink: %v, %v", info, err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "hi" {
		t.Errorf("target = %q, want %q", got, "hi")
	}
}

func TestWrite_RefusesNonRegularFile(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": "/dev/null", "content": "x"})
	if !res.IsError || !strings.Contains(res.Content, "not a regular file") {
		t.Errorf("expected a not-a-regular-file error, got %+v", res)
	}
}
