package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func mustWriteTemp(t *testing.T, content string) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "edit_test_*.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(content)
	_ = f.Close()
	return f.Name()
}

func TestEdit_Replacements(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		old, new   string
		replaceAll bool
		wantErr    string
		wantFile   string
	}{
		{name: "unique replacement", content: "hello world\n", old: "hello", new: "goodbye", wantFile: "goodbye world\n"},
		{name: "replace all", content: "aaa bbb aaa ccc aaa\n", old: "aaa", new: "zzz", replaceAll: true, wantFile: "zzz bbb zzz ccc zzz\n"},
		{name: "non-unique without replace_all", content: "aaa bbb aaa\n", old: "aaa", new: "zzz", wantErr: "not unique"},
		{name: "no match", content: "hello world\n", old: "notpresent", new: "replacement", wantErr: "no match"},
		{name: "CRLF multi-line", content: "line1\r\nline2\r\nline3\r\n", old: "line1\nline2", new: "first\nsecond\nextra", wantFile: "first\r\nsecond\r\nextra\r\nline3\r\n"},
		{name: "CRLF retry respects uniqueness", content: "a\r\nb\r\nx\r\na\r\nb\r\n", old: "a\nb", new: "c\nd", wantErr: "not unique"},
		{name: "CRLF retry with replace_all", content: "a\r\nb\r\nx\r\na\r\nb\r\n", old: "a\nb", new: "c\nd", replaceAll: true, wantFile: "c\r\nd\r\nx\r\nc\r\nd\r\n"},
		{name: "CRLF retry new string with CRLF", content: "a\r\nb\r\n", old: "a\nb", new: "x\r\ny", wantFile: "x\r\ny\r\n"},
		{name: "CRLF old starts with LF", content: "f {\r\n}\r\n", old: "\n}", new: "\n\tx\n}", wantFile: "f {\r\n\tx\r\n}\r\n"},
		{name: "CRLF one-line old, LF new", content: "a\r\nb\r\n", old: "a", new: "a\nx", wantFile: "a\r\nx\r\nb\r\n"},
		{name: "LF file unaffected", content: "line1\nline2\nline3\n", old: "line1\nline2", new: "first\nsecond", wantFile: "first\nsecond\nline3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := mustWriteTemp(t, tt.content)
			res := runTool(t, context.Background(), &EditTool{}, map[string]any{
				"path":        path,
				"old_string":  tt.old,
				"new_string":  tt.new,
				"replace_all": tt.replaceAll,
			})
			got, _ := os.ReadFile(path)
			if tt.wantErr != "" {
				if !res.IsError {
					t.Fatalf("expected IsError, got %q", res.Content)
				}
				if !strings.Contains(res.Content, tt.wantErr) {
					t.Errorf("expected %q in error, got %q", tt.wantErr, res.Content)
				}
				if string(got) != tt.content {
					t.Errorf("file changed: got %q, want %q", got, tt.content)
				}
				return
			}
			if res.IsError {
				t.Fatalf("unexpected IsError: %s", res.Content)
			}
			if string(got) != tt.wantFile {
				t.Errorf("got %q, want %q", got, tt.wantFile)
			}
		})
	}
}

func TestEdit_MissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonexistent.txt")
	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "x",
		"new_string": "y",
	})
	if !res.IsError {
		t.Fatal("expected IsError for missing file")
	}
}

func TestEdit_EmptyOldStringRejected(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		replaceAll bool
	}{
		{"single", "abc", false},
		{"replace_all", "abc", true},
		{"empty_file", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := mustWriteTemp(t, tc.content)
			res := runTool(t, context.Background(), &EditTool{}, map[string]any{
				"path":        path,
				"old_string":  "",
				"new_string":  "X",
				"replace_all": tc.replaceAll,
			})
			if !res.IsError {
				t.Fatalf("expected IsError for empty old_string, got %q", res.Content)
			}
			if !strings.Contains(res.Content, "write tool") {
				t.Errorf("expected hint to use the write tool, got %q", res.Content)
			}
			got, _ := os.ReadFile(path)
			if string(got) != tc.content {
				t.Errorf("file changed: got %q, want %q", string(got), tc.content)
			}
		})
	}
}

func TestEdit_RefusesFileChangedSinceRead(t *testing.T) {
	path := mustWriteTemp(t, "hello world\n")
	ctx, sess := makeSessionCtx()
	sess.MarkRead(path)

	if err := os.WriteFile(path, []byte("hello there, longer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, ctx, &EditTool{}, map[string]any{
		"path": path, "old_string": "hello", "new_string": "bye",
	})
	if !res.IsError || !strings.Contains(res.Content, "changed since it was read") ||
		!strings.Contains(res.Content, "read it again") {
		t.Fatalf("expected a changed-since-read error, got %+v", res)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "hello there, longer\n" {
		t.Errorf("file was modified: %q", got)
	}

	sess.MarkRead(path)
	res = runTool(t, ctx, &EditTool{}, map[string]any{
		"path": path, "old_string": "hello", "new_string": "bye",
	})
	if res.IsError {
		t.Fatalf("edit after a new read failed: %s", res.Content)
	}
}

func TestEdit_SecondEditWithoutReadWorks(t *testing.T) {
	path := mustWriteTemp(t, "one two three\n")
	ctx, sess := makeSessionCtx()
	sess.MarkRead(path)

	for _, pair := range [][2]string{{"one", "1"}, {"two", "2"}} {
		res := runTool(t, ctx, &EditTool{}, map[string]any{
			"path": path, "old_string": pair[0], "new_string": pair[1],
		})
		if res.IsError {
			t.Fatalf("edit %q failed: %s", pair[0], res.Content)
		}
	}
	got, _ := os.ReadFile(path)
	if string(got) != "1 2 three\n" {
		t.Errorf("got %q", got)
	}
}

func TestEdit_KeepsModeAndLeavesNoTempFile(t *testing.T) {
	path := mustWriteTemp(t, "hello\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path": path, "old_string": "hello", "new_string": "bye",
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("expected only the edited file in the folder, got %d entries", len(entries))
	}
}

func TestEdit_WritesThroughSymlink(t *testing.T) {
	skipOnWindows(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	link := filepath.Join(dir, "link.txt")
	if err := os.WriteFile(target, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.txt", link); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path": link, "old_string": "hello", "new_string": "bye",
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link is no longer a symlink: %v, %v", info, err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "bye\n" {
		t.Errorf("target = %q, want %q", got, "bye\n")
	}
}

func TestEditRefusesAHugeFile(t *testing.T) {
	path := mustWriteTemp(t, "needle")
	edit := func(size int64) Result {
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		return runTool(t, t.Context(), &EditTool{}, map[string]any{"path": path, "old_string": "needle", "new_string": "thread"})
	}
	if res := edit(10<<20 + 1); !res.IsError || !strings.Contains(res.Content, "larger than 10 MB; use the shell tool") {
		t.Errorf("over the limit: %+v, want an error about the size", res)
	}
	if res := edit(10 << 20); res.IsError {
		t.Errorf("at the limit: %+v, want no error", res)
	}
}
