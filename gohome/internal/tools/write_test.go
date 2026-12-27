package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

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

func TestWrite_RefusesNonRegularFile(t *testing.T) {
	skipOnWindows(t)
	res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": "/dev/null", "content": "x"})
	if !res.IsError || !strings.Contains(res.Content, "not a regular file") {
		t.Errorf("expected a not-a-regular-file error, got %+v", res)
	}
}

var fileWriters = []struct {
	tool Tool
	in   map[string]any
}{
	{WriteTool{}, map[string]any{"content": "new"}},
	{EditTool{}, map[string]any{"old_string": "old", "new_string": "new"}},
}

func TestFileWriters_KeepModeAndLeaveNoTempFile(t *testing.T) {
	for _, w := range fileWriters {
		t.Run(w.tool.Name(), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "run.sh")
			if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}
			w.in["path"] = path
			if res := runTool(t, context.Background(), w.tool, w.in); res.IsError {
				t.Fatalf("unexpected IsError: %s", res.Content)
			}
			if got, _ := os.ReadFile(path); string(got) != "new" {
				t.Errorf("file = %q, want %q", got, "new")
			}
			if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
				t.Errorf("mode = %v, want 0755", info.Mode().Perm())
			}
			if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
				t.Errorf("the folder holds %d entries, want only the file", len(entries))
			}
		})
	}
}

func TestFileWriters_WriteThroughSymlink(t *testing.T) {
	skipOnWindows(t)
	for _, w := range fileWriters {
		for _, dangling := range []bool{false, true} {
			if dangling && w.tool.Name() == "edit" {
				continue
			}
			t.Run(fmt.Sprintf("%s/dangling %v", w.tool.Name(), dangling), func(t *testing.T) {
				dir := t.TempDir()
				target, link := filepath.Join(dir, "target.txt"), filepath.Join(dir, "link.txt")
				if !dangling {
					if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink("target.txt", link); err != nil {
					t.Fatal(err)
				}
				w.in["path"] = link
				if res := runTool(t, context.Background(), w.tool, w.in); res.IsError {
					t.Fatalf("unexpected IsError: %s", res.Content)
				}
				if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Fatalf("link is no longer a symlink: %v, %v", info, err)
				}
				if got, _ := os.ReadFile(target); string(got) != "new" {
					t.Errorf("target = %q, want %q", got, "new")
				}
			})
		}
	}
}

func TestWrite_NewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newfile.txt")
	if res := runTool(t, context.Background(), &WriteTool{}, map[string]any{"path": path, "content": "hello world"}); res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "hello world" {
		t.Errorf("file = %q, %v, want %q", got, err, "hello world")
	}
}
