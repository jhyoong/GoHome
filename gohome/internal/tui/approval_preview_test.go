package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

func toolInput(t *testing.T, v map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func tempFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.go")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func sendFileReq(t *testing.T, m *Model, id, tool string, in map[string]any) {
	t.Helper()
	sendReq(m, guard.ApprovalRequest{SessionID: id, Tool: tool, Input: toolInput(t, in)})
}

func previewOf(tool string, input json.RawMessage) *callPreview {
	return newCallPreview(tool, input, readTargetFile(tool, input, ""))
}

func previewText(p *callPreview) string {
	texts := make([]string, len(p.rows))
	for i, r := range p.rows {
		texts[i] = r.text
	}
	return strings.Join(texts, "\n")
}

func contentLines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "content %d\n", i)
	}
	return b.String()
}

func TestPreviewEdit(t *testing.T) {
	path := tempFile(t, "one\ntwo\nthree\n")
	in := map[string]any{"path": path, "old_string": "two", "new_string": "2"}
	p := previewOf("edit", toolInput(t, in))
	if p == nil || StripAnsi(p.note) != "+1 -1" {
		t.Fatalf("preview = %+v, want the note +1 -1", p)
	}
	if got, want := previewText(p), readTargetFile("edit", toolInput(t, in), "").diff; got != want || want == "" {
		t.Errorf("lines = %q, want %q", got, want)
	}

	m := sizedModel(200, 24)
	addChild(m, "c1", "Write tests", true, "")
	sendFileReq(t, m, "c1", "edit", in)
	out := viewText(m)
	for _, row := range [][]string{{path, "+1 -1"}, {"2  - two"}, {"2  + 2"}, {"2  always  every edit call"}} {
		if rowWith(out, row...) == "" {
			t.Errorf("no row with %q:\n%s", row, out)
		}
	}
}

func TestPreviewEditReplaceAll(t *testing.T) {
	path := tempFile(t, "x\nx\n")
	p := previewOf("edit", toolInput(t, map[string]any{"path": path, "old_string": "x", "new_string": "y", "replace_all": true}))
	if p == nil || StripAnsi(p.note) != "+1 -1 · every match" {
		t.Errorf("preview = %+v, want a note that every match changes", p)
	}
}

func TestPreviewEditThatWillFail(t *testing.T) {
	twice := tempFile(t, "x\nx\n")
	gone := filepath.Join(t.TempDir(), "gone")
	huge := tempFile(t, "x\n")
	if err := os.Truncate(huge, 10<<20+1); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		all  bool
		want string
	}{
		{twice, false, "2 matches: the edit will fail"},
		{gone, false, "cannot read the file"},
		{gone, true, "cannot read the file"},
		{huge, false, "cannot read the file"},
	} {
		in := map[string]any{"path": c.path, "old_string": "x", "new_string": "y", "replace_all": c.all}
		m := sizedModel(200, 24)
		sendFileReq(t, m, "main", "edit", in)
		if out := viewText(m); rowWith(out, c.path, c.want) == "" || rowWith(out, "1  - x") == "" || strings.Contains(out, "+1 -1") {
			t.Errorf("replace_all %v: want the note %q and the diff:\n%s", c.all, c.want, out)
		}
	}
}

func TestPreviewEditNoMatch(t *testing.T) {
	path := tempFile(t, "one\n")
	m := sizedModel(80, 24)
	sendFileReq(t, m, "main", "edit", map[string]any{"path": path, "old_string": "gone", "new_string": "y"})
	if out := viewText(m); rowWith(out, "No diff: the old text is not in the file") == "" {
		t.Errorf("no note about the missing text:\n%s", out)
	}
}

func TestPreviewWriteNewAndReplace(t *testing.T) {
	old := tempFile(t, "old")
	for path, want := range map[string]string{
		old:                               "replaces the file · 3 lines",
		filepath.Join(t.TempDir(), "new"): "new file · 3 lines",
	} {
		p := previewOf("write", toolInput(t, map[string]any{"path": path, "content": "a\nb\nc"}))
		if p == nil || StripAnsi(p.note) != want {
			t.Errorf("preview = %+v, want the note %q", p, want)
		}
	}
}

func TestPreviewWriteTrailingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new")
	for content, want := range map[string]string{"a\nb\n": "new file · 2 lines", "a": "new file · 1 line", "": "new file · 0 lines", "\n": "new file · 1 line"} {
		p := previewOf("write", toolInput(t, map[string]any{"path": path, "content": content}))
		if p == nil || StripAnsi(p.note) != want {
			t.Errorf("%q: preview = %+v, want the note %q", content, p, want)
		}
	}
}

func TestPreviewOtherToolsAndBadInput(t *testing.T) {
	if p := previewOf("shell", []byte(`{"path":"a","content":"b"}`)); p != nil {
		t.Errorf("shell has a preview: %+v", p)
	}
	for _, in := range []string{`{`, `{}`, `[]`, `{"path":7}`} {
		for _, tool := range []string{"edit", "write"} {
			if p := previewOf(tool, []byte(in)); p != nil {
				t.Errorf("%s %s has a preview: %+v", tool, in, p)
			}
		}
	}
}

func TestPreviewCapsAt8(t *testing.T) {
	m := sizedModel(80, 24)
	sendFileReq(t, m, "main", "write", map[string]any{"path": "/nowhere/new.txt", "content": contentLines(24)})
	out := viewText(m)
	if rowWith(out, " 8  + content 8") == "" || rowWith(out, "content 9") != "" || rowWith(out, "+16 more lines · v shows all") == "" {
		t.Errorf("want 8 lines and the count of the rest:\n%s", out)
	}
}

func TestPreviewExpandScroll(t *testing.T) {
	m := sizedModel(80, 24)
	sendFileReq(t, m, "main", "write", map[string]any{"path": "/nowhere/new.txt", "content": contentLines(60)})
	typeRunes(m, "v")
	out := viewText(m)
	if rowWith(out, "content 9") == "" || rowWith(out, "of 60 · PgUp/PgDn scroll · v show less") == "" {
		t.Fatalf("want a longer window with its position:\n%s", out)
	}
	for range 20 {
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
		m.View()
	}
	out = viewText(m)
	if rowWith(out, "content 60") == "" || rowWith(out, "1  once") == "" || rowWith(out, "/nowhere/new.txt") == "" {
		t.Errorf("want the last line, with the path and the options in view:\n%s", out)
	}
	typeRunes(m, "v")
	if out = viewText(m); rowWith(out, "content 8") == "" || rowWith(out, "content 9") != "" {
		t.Errorf("want 8 lines again:\n%s", out)
	}
}

func TestPreviewShortWindow(t *testing.T) {
	m := sizedModel(80, 12)
	sendFileReq(t, m, "main", "write", map[string]any{"path": "/nowhere/new.txt", "content": contentLines(24)})
	out := viewText(m)
	if n := strings.Count(out, "\n") + 1; n > 12 {
		t.Errorf("%d lines, want at most 12:\n%s", n, out)
	}
	if rowWith(out, "v shows the file") == "" || rowWith(out, "content") != "" || rowWith(out, "Esc deny and stop") == "" {
		t.Errorf("want the short form:\n%s", out)
	}
	typeRunes(m, "v")
	if out = viewText(m); rowWith(out, "content 1") == "" || rowWith(out, "1  once") == "" {
		t.Errorf("want a window after v:\n%s", out)
	}
}

func TestPreviewSanitized(t *testing.T) {
	m := sizedModel(80, 24)
	sendFileReq(t, m, "main", "write", map[string]any{"path": "/nowhere/new.txt", "content": "a\x1b]52;c;aGk=\x07b\u202ec\ttab\n"})
	view := m.View().Content
	assertNoRawControls(t, view)
	if strings.Contains(view, "\u202e") || strings.Contains(view, "\t") {
		t.Errorf("a bidi control or a tab is left: %q", view)
	}
}

func TestPreviewLargeWrite(t *testing.T) {
	for name, content := range map[string]string{
		"one line":   strings.Repeat("x", 5<<20),
		"many lines": strings.Repeat("some text\n", 200_000),
	} {
		m := sizedModel(80, 24)
		sendFileReq(t, m, "main", "write", map[string]any{"path": "/nowhere/new.txt", "content": content})
		typeRunes(m, "v")
		start := time.Now()
		for range 10 {
			pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
			for _, l := range strings.Split(viewText(m), "\n") {
				if VisualWidth(l) > 80 {
					t.Fatalf("%s: line too wide: %.100q", name, l)
				}
			}
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s: 10 frames took %v", name, d)
		}
	}
}

func TestPreviewEditEmptyOldText(t *testing.T) {
	path := tempFile(t, "one\n")
	m := sizedModel(80, 24)
	sendFileReq(t, m, "main", "edit", map[string]any{"path": path, "old_string": "", "new_string": "y"})
	if out := viewText(m); rowWith(out, "No diff: old_string is empty, so the edit will fail") == "" {
		t.Errorf("no note about the empty old text:\n%s", out)
	}
}

func TestPreviewWriteUnreadableFolder(t *testing.T) {
	in := toolInput(t, map[string]any{"path": "f", "content": "a"})
	if p := newCallPreview("write", in, targetFile{}); StripAnsi(p.note) != "cannot check the file · 1 line" {
		t.Errorf("note = %q", StripAnsi(p.note))
	}
}
