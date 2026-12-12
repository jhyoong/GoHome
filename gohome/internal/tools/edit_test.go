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

func TestEdit_UniqueReplacement(t *testing.T) {
	path := mustWriteTemp(t, "hello world\n")

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "hello",
		"new_string": "goodbye",
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}

	got, _ := os.ReadFile(path)
	if string(got) != "goodbye world\n" {
		t.Errorf("got %q, want %q", string(got), "goodbye world\n")
	}
}

func TestEdit_ReplaceAll(t *testing.T) {
	path := mustWriteTemp(t, "aaa bbb aaa ccc aaa\n")

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":        path,
		"old_string":  "aaa",
		"new_string":  "zzz",
		"replace_all": true,
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}

	got, _ := os.ReadFile(path)
	if strings.Contains(string(got), "aaa") {
		t.Errorf("expected no 'aaa' remaining, got %q", string(got))
	}
	if strings.Count(string(got), "zzz") != 3 {
		t.Errorf("expected 3 'zzz' occurrences, got %q", string(got))
	}
}

func TestEdit_ErrorOnNonUniqueWithoutReplaceAll(t *testing.T) {
	path := mustWriteTemp(t, "aaa bbb aaa\n")

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "aaa",
		"new_string": "zzz",
	})
	if !res.IsError {
		t.Fatal("expected IsError when old_string is not unique")
	}
	if !strings.Contains(res.Content, "not unique") {
		t.Errorf("expected 'not unique' in error, got %q", res.Content)
	}
}

func TestEdit_ErrorOnNoMatch(t *testing.T) {
	path := mustWriteTemp(t, "hello world\n")

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "notpresent",
		"new_string": "replacement",
	})
	if !res.IsError {
		t.Fatal("expected IsError when old_string not found")
	}
	if !strings.Contains(res.Content, "no match") {
		t.Errorf("expected 'no match' in error, got %q", res.Content)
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

func TestEdit_CRLFMultiLine(t *testing.T) {
	path := mustWriteTemp(t, "line1\r\nline2\r\nline3\r\n")

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "line1\nline2",
		"new_string": "first\nsecond\nextra",
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}

	got, _ := os.ReadFile(path)
	want := "first\r\nsecond\r\nextra\r\nline3\r\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", string(got), want)
	}
}

func TestEdit_CRLFRetryRespectsUniqueness(t *testing.T) {
	content := "a\r\nb\r\nx\r\na\r\nb\r\n"
	path := mustWriteTemp(t, content)

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "a\nb",
		"new_string": "c\nd",
	})
	if !res.IsError {
		t.Fatalf("expected IsError for non-unique CRLF match, got %q", res.Content)
	}
	if !strings.Contains(res.Content, "not unique") {
		t.Errorf("expected 'not unique' in error, got %q", res.Content)
	}
	got, _ := os.ReadFile(path)
	if string(got) != content {
		t.Errorf("file changed: got %q", string(got))
	}

	res = runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":        path,
		"old_string":  "a\nb",
		"new_string":  "c\nd",
		"replace_all": true,
	})
	if res.IsError {
		t.Fatalf("unexpected IsError with replace_all: %s", res.Content)
	}
	got, _ = os.ReadFile(path)
	want := "c\r\nd\r\nx\r\nc\r\nd\r\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", string(got), want)
	}
}

func TestEdit_CRLFRetryNewStringWithCRLF(t *testing.T) {
	path := mustWriteTemp(t, "a\r\nb\r\n")

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "a\nb",
		"new_string": "x\r\ny",
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}
	got, _ := os.ReadFile(path)
	if want := "x\r\ny\r\n"; string(got) != want {
		t.Errorf("got %q, want %q", string(got), want)
	}
}

func TestEdit_LFFileUnaffected(t *testing.T) {
	path := mustWriteTemp(t, "line1\nline2\nline3\n")

	res := runTool(t, context.Background(), &EditTool{}, map[string]any{
		"path":       path,
		"old_string": "line1\nline2",
		"new_string": "first\nsecond",
	})
	if res.IsError {
		t.Fatalf("unexpected IsError: %s", res.Content)
	}

	got, _ := os.ReadFile(path)
	want := "first\nsecond\nline3\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", string(got), want)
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
	// Windows keeps only the read-only bit, so check the mode elsewhere.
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
