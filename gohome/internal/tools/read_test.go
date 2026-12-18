package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/tools/toolstest"
)

func mustTempFile(t *testing.T, lines int) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "read_test_*.txt")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= lines; i++ {
		_, _ = fmt.Fprintf(f, "line %d\n", i)
	}
	_ = f.Close()
	return f.Name()
}

func TestRead_BasicLineNumbers(t *testing.T) {
	path := mustTempFile(t, 3)
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})

	if res.IsError {
		t.Fatalf("unexpected error result: %s", res.Content)
	}
	lines := strings.Split(strings.TrimRight(res.Content, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 output lines, got %d:\n%s", len(lines), res.Content)
	}
	// Each line should be "<lineno>\t<content>"
	for i, l := range lines {
		want := fmt.Sprintf("%d\tline %d", i+1, i+1)
		if !strings.HasPrefix(l, want) {
			t.Errorf("line %d: got %q, want prefix %q", i+1, l, want)
		}
	}
}

func TestRead_OffsetAndLimit(t *testing.T) {
	path := mustTempFile(t, 10)
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path, "offset": 3, "limit": 4})

	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	lines := strings.Split(strings.TrimRight(res.Content, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 lines, got %d", len(lines))
	}
	// First returned line should have lineno 3
	if !strings.HasPrefix(lines[0], "3\t") {
		t.Errorf("expected first line to be lineno 3, got %q", lines[0])
	}
	// Last returned line should have lineno 6
	if !strings.HasPrefix(lines[3], "6\t") {
		t.Errorf("expected last line to be lineno 6, got %q", lines[3])
	}
}

func TestRead_MissingFile(t *testing.T) {
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": "/nonexistent/definitely/missing.txt"})
	if !res.IsError {
		t.Fatal("expected IsError for missing file")
	}
	if res.Content == "" {
		t.Error("expected non-empty error message")
	}
}

func TestRead_Default2000Cap(t *testing.T) {
	path := mustTempFile(t, 2500)
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})

	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	lines := strings.Split(strings.TrimRight(res.Content, "\n"), "\n")
	if len(lines) != 2000 {
		t.Fatalf("expected 2000 lines (default cap), got %d", len(lines))
	}
}

func TestRead_RelativePath(t *testing.T) {
	// The path passed to the tool is absolute; the file is only named rel.txt.
	dir := t.TempDir()
	path := filepath.Join(dir, "rel.txt")
	_ = os.WriteFile(path, []byte("hello\n"), 0644)

	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	if !strings.Contains(res.Content, "hello") {
		t.Errorf("expected 'hello' in output, got %q", res.Content)
	}
}

func TestRead_HugeLineTruncated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "huge.txt")
	long := strings.Repeat("a", 2*1024*1024)
	if err := os.WriteFile(path, []byte("first\n"+long+"\nlast\n"), 0644); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	lines := strings.Split(strings.TrimRight(res.Content, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}
	want := "2\t" + strings.Repeat("a", maxReadLineRunes) + readLineTruncatedMarker
	if lines[1] != want {
		t.Errorf("line 2 not truncated as expected: len=%d", len(lines[1]))
	}
	if lines[2] != "3\tlast" {
		t.Errorf("line 3: got %q", lines[2])
	}
}

func TestRead_MultiByteLineCutOnRuneBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mb.txt")
	long := strings.Repeat("é世", maxReadLineRunes) // 2*max runes
	if err := os.WriteFile(path, []byte(long+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	line := strings.TrimSuffix(res.Content, "\n")
	body := strings.TrimPrefix(line, "1\t")
	if !strings.HasSuffix(body, readLineTruncatedMarker) {
		t.Fatalf("missing marker: %q", body[len(body)-40:])
	}
	body = strings.TrimSuffix(body, readLineTruncatedMarker)
	if !utf8.ValidString(body) {
		t.Fatal("truncated line is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(body); n != maxReadLineRunes {
		t.Errorf("expected %d runes, got %d", maxReadLineRunes, n)
	}
}

func TestRead_OutputByteCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.txt")
	var b strings.Builder
	line := strings.Repeat("x", 1000)
	for i := 0; i < 500; i++ {
		b.WriteString(line)
		b.WriteString("\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	if len(res.Content) > maxReadOutputBytes+200 {
		t.Errorf("output too large: %d bytes", len(res.Content))
	}
	lines := strings.Split(strings.TrimRight(res.Content, "\n"), "\n")
	note := lines[len(lines)-1]
	lastLine := lines[len(lines)-2]
	var n int
	if _, err := fmt.Sscanf(lastLine, "%d\t", &n); err != nil {
		t.Fatalf("cannot parse last line number from %q: %v", lastLine[:20], err)
	}
	want := fmt.Sprintf("[output truncated at line %d; use offset=%d to continue]", n, n+1)
	if note != want {
		t.Errorf("note: got %q, want %q", note, want)
	}
	if n >= 500 || n < 50 {
		t.Errorf("unexpected last line %d", n)
	}

	// Continuing from the suggested offset starts at the next line.
	res2 := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path, "offset": n + 1})
	if !strings.HasPrefix(res2.Content, fmt.Sprintf("%d\t", n+1)) {
		t.Errorf("continuation did not start at line %d", n+1)
	}
}

func TestRead_NoTrailingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonl.txt")
	if err := os.WriteFile(path, []byte("one\r\ntwo\nthree"), 0644); err != nil {
		t.Fatal(err)
	}
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	want := "1\tone\n2\ttwo\n3\tthree\n"
	if res.Content != want {
		t.Errorf("got %q, want %q", res.Content, want)
	}
}

func writeTestPNG(t *testing.T, w, h int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pic.png")
	imagetest.WritePNG(t, p, w, h)
	return p
}

func imageCtx(t *testing.T) (context.Context, *toolstest.Session) {
	t.Helper()
	sess := toolstest.NewSession(t.TempDir(), "")
	sess.SetImageDir(filepath.Join(t.TempDir(), "images"))
	return WithSession(context.Background(), sess), sess
}

func TestRead_ImageReturnsImage(t *testing.T) {
	path := writeTestPNG(t, 3136, 1000)
	ctx, sess := imageCtx(t)
	res := runTool(t, ctx, &ReadTool{}, map[string]any{"path": path})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	want := "Image: " + path + " (1568x500, resized from 3136x1000)"
	if res.Content != want {
		t.Fatalf("content = %q, want %q", res.Content, want)
	}
	if len(res.Images) != 1 {
		t.Fatalf("images = %d, want 1", len(res.Images))
	}
	if !sess.HasRead(path) {
		t.Error("file not marked as read")
	}
}

func TestRead_ImageIgnoresOffsetLimit(t *testing.T) {
	path := writeTestPNG(t, 3136, 1000)
	ctx, _ := imageCtx(t)
	res := runTool(t, ctx, &ReadTool{}, map[string]any{"path": path, "offset": 5, "limit": 1})
	want := "Image: " + path + " (1568x500, resized from 3136x1000)"
	if res.IsError || res.Content != want || len(res.Images) != 1 {
		t.Fatalf("got %+v", res)
	}
}

func TestRead_ImageTooLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.png")
	if err := os.WriteFile(path, imagetest.HugePNG(10000, 10000), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, _ := imageCtx(t)
	res := runTool(t, ctx, &ReadTool{}, map[string]any{"path": path})
	if !res.IsError || !strings.Contains(res.Content, "megapixels") {
		t.Fatalf("got %+v", res)
	}
}

func TestRead_ImageNoSession(t *testing.T) {
	path := writeTestPNG(t, 10, 10)
	res := runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path})
	if !res.IsError || res.Content != "read: cannot return image without a session" {
		t.Fatalf("got %+v", res)
	}
}

func TestRead_TextUnchanged(t *testing.T) {
	path := mustTempFile(t, 2)
	ctx, _ := imageCtx(t)
	res := runTool(t, ctx, &ReadTool{}, map[string]any{"path": path})
	if res.IsError || !strings.HasPrefix(res.Content, "1\tline 1\n2\tline 2") || len(res.Images) != 0 {
		t.Fatalf("got %+v", res)
	}
}

// changeOnMark is a session that appends a line to the file each time it is
// marked as read, like a write that lands right after the stamp is taken.
type changeOnMark struct{ *toolstest.Session }

func (s changeOnMark) MarkRead(path string) {
	s.Session.MarkRead(path)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err == nil {
		_, _ = f.WriteString("changed after the stamp\n")
		_ = f.Close()
	}
}

// TestRead_StampTakenBeforeReading checks that read takes the file stamp
// before it reads the text. A change after the stamp is then either in the
// text or shows as a change since the read, never hidden by a newer stamp.
func TestRead_StampTakenBeforeReading(t *testing.T) {
	path := mustTempFile(t, 2)
	sess := changeOnMark{toolstest.NewSession(t.TempDir(), "")}
	res := runTool(t, WithSession(context.Background(), sess), &ReadTool{}, map[string]any{"path": path})
	if res.IsError || !strings.Contains(res.Content, "3\tchanged after the stamp") {
		t.Fatalf("got %+v, want the text read after the stamp", res)
	}
	if !sess.ChangedSinceRead(path) {
		t.Error("ChangedSinceRead = false, want true: the file changed after the stamp")
	}
}
