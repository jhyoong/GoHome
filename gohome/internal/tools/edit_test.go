package tools

import (
	"context"
	"os"
	"path/filepath"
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
