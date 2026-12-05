package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests for Task 6.7: read-before-edit enforcement via SessionState.

func makeSessionCtx() (context.Context, *fakeSession) {
	sess := newFakeSession("/tmp")
	ctx := WithSession(context.Background(), sess)
	return ctx, sess
}

func execReadWithCtx(t *testing.T, ctx context.Context, input any) Result {
	t.Helper()
	raw, _ := json.Marshal(input)
	rt := &ReadTool{}
	res, err := rt.Execute(ctx, raw, NullSink{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return res
}

func execEditWithCtx(t *testing.T, ctx context.Context, input any) Result {
	t.Helper()
	raw, _ := json.Marshal(input)
	et := &EditTool{}
	res, err := et.Execute(ctx, raw, NullSink{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return res
}

func TestRead_MarksPathInSession(t *testing.T) {
	path := mustTempFile(t, 3)
	ctx, sess := makeSessionCtx()

	res := execReadWithCtx(t, ctx, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	if !sess.HasRead(path) {
		t.Error("expected session to have path marked as read after ReadTool")
	}
}

func TestEdit_UnreadFileReturnsMustReadFirst(t *testing.T) {
	path := mustWriteTemp(t, "hello world\n")
	ctx, _ := makeSessionCtx()
	// Do NOT read the file first.

	res := execEditWithCtx(t, ctx, map[string]any{
		"path":       path,
		"old_string": "hello",
		"new_string": "goodbye",
	})
	if !res.IsError {
		t.Fatal("expected IsError because file was not read first")
	}
	if !strings.Contains(res.Content, "must be read first") {
		t.Errorf("expected 'must be read first' in error, got %q", res.Content)
	}
}

func TestEdit_AfterReadSucceeds(t *testing.T) {
	path := mustWriteTemp(t, "hello world\n")
	ctx, _ := makeSessionCtx()

	// Read first.
	res := execReadWithCtx(t, ctx, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected read error: %s", res.Content)
	}

	// Now edit should succeed.
	res = execEditWithCtx(t, ctx, map[string]any{
		"path":       path,
		"old_string": "hello",
		"new_string": "goodbye",
	})
	if res.IsError {
		t.Fatalf("unexpected edit error: %s", res.Content)
	}

	got, _ := os.ReadFile(path)
	if string(got) != "goodbye world\n" {
		t.Errorf("got %q, want %q", string(got), "goodbye world\n")
	}
}

func TestEdit_NoSessionSkipsCheck(t *testing.T) {
	// Without a session in context, edit should work without requiring a prior read.
	path := mustWriteTemp(t, "hello world\n")

	raw, _ := json.Marshal(map[string]any{
		"path":       path,
		"old_string": "hello",
		"new_string": "goodbye",
	})
	et := &EditTool{}
	res, err := et.Execute(context.Background(), raw, NullSink{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected success when no session in context, got: %s", res.Content)
	}
}

func TestEdit_AfterWriteSucceeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.txt")
	ctx, _ := makeSessionCtx()

	raw, _ := json.Marshal(map[string]any{"path": path, "content": "hello world\n"})
	res, err := (&WriteTool{}).Execute(ctx, raw, NullSink{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected write error: %s", res.Content)
	}

	// No read: the write alone should satisfy read-before-edit.
	res = execEditWithCtx(t, ctx, map[string]any{
		"path":       path,
		"old_string": "hello",
		"new_string": "goodbye",
	})
	if res.IsError {
		t.Fatalf("unexpected edit error: %s", res.Content)
	}
}

func TestResolvePath(t *testing.T) {
	base := t.TempDir()
	sess := newFakeSession(base)
	sess.SetDir(filepath.Join(base, "sub"))
	ctx := WithSession(context.Background(), sess)
	abs := filepath.Join(base, "x.txt")
	cases := []struct {
		ctx      context.Context
		in, want string
	}{
		{ctx, "a.txt", filepath.Join(base, "sub", "a.txt")},
		{ctx, abs, abs},
		{ctx, "", ""},
		{context.Background(), "a.txt", "a.txt"},
	}
	for _, c := range cases {
		if got := ResolvePath(c.ctx, c.in); got != c.want {
			t.Errorf("ResolvePath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFileTools_RelativePathUsesShellDir(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	sess := newFakeSession(base)
	sess.SetDir(sub)
	ctx := WithSession(context.Background(), sess)

	raw, _ := json.Marshal(map[string]any{"path": "a.txt", "content": "hello\n"})
	res, err := WriteTool{}.Execute(ctx, raw, NullSink{})
	if err != nil || res.IsError {
		t.Fatalf("write: %v %s", err, res.Content)
	}
	if _, err := os.Stat(filepath.Join(sub, "a.txt")); err != nil {
		t.Fatalf("file not written in shell folder: %v", err)
	}

	res = execReadWithCtx(t, ctx, map[string]any{"path": "a.txt"})
	if res.IsError || !strings.Contains(res.Content, "hello") {
		t.Fatalf("read: %s", res.Content)
	}

	res = execEditWithCtx(t, ctx, map[string]any{"path": "a.txt", "old_string": "hello", "new_string": "bye"})
	if res.IsError {
		t.Fatalf("edit: %s", res.Content)
	}
	data, _ := os.ReadFile(filepath.Join(sub, "a.txt"))
	if string(data) != "bye\n" {
		t.Errorf("content = %q, want %q", data, "bye\n")
	}
}
