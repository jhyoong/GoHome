package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestEditorRenderEmpty(t *testing.T) {
	e := NewEditor(80, 24)
	lines := e.Render(80)
	if len(lines) < 5 {
		t.Errorf("expected at least 5 lines, got %d", len(lines))
	}
	if !strings.Contains(lines[0], "─") {
		t.Errorf("first line should be border, got %q", lines[0])
	}
}

func TestEditorRenderWithContent(t *testing.T) {
	e := NewEditor(80, 24)
	e.InsertText("h")
	e.InsertText("i")
	lines := e.Render(80)
	joined := strings.Join(lines, "\n")
	plain := StripAnsi(joined)
	if !strings.Contains(plain, "hi") {
		t.Errorf("content 'hi' not found in render: %q", plain)
	}
}

func TestEditorInsertText(t *testing.T) {
	for _, c := range []struct {
		name    string
		inserts []string
		want    string
	}{
		{"typed newline", []string{"a", "\n", "b"}, "a\nb"},
		{"single line", []string{"hello"}, "hello"},
		{"multi line", []string{"line1\nline2\nline3"}, "line1\nline2\nline3"},
		{"at the cursor", []string{"a", "b", "X\nY"}, "abX\nY"},
		{"strips carriage returns", []string{"line1\r\nline2\r\n"}, "line1\nline2\n"},
		{"replaces a tab", []string{"a\tb"}, "a    b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := NewEditor(80, 24)
			for _, s := range c.inserts {
				e.InsertText(s)
			}
			if got := e.Value(); got != c.want {
				t.Errorf("Value() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestEditorDynamicHeight(t *testing.T) {
	e := NewEditor(80, 30)
	for i := 0; i < 10; i++ {
		if i > 0 {
			e.InsertText("\n")
		}
		e.InsertText("x")
	}
	lines := e.Render(80)
	maxH := 9
	if len(lines) > maxH+2 {
		t.Errorf("editor rendered %d lines, expected <= %d (maxH=%d + 2 borders)", len(lines), maxH+2, maxH)
	}
}

func TestWrapLine(t *testing.T) {
	for _, c := range []struct {
		name        string
		text        string
		width       int
		rows        int
		row0RuneLen int
		row1Start   int
	}{
		{"short", "hello", 20, 1, 5, 0},
		{"exact width", "12345", 5, 1, 5, 0},
		{"long word", "abcdefghij", 5, 2, 5, 5},
		{"word boundary", "hello world foo", 12, 2, 12, 0},
		{"empty", "", 20, 1, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			rows := wrapLine(c.text, 0, c.width)
			if len(rows) != c.rows {
				t.Fatalf("expected %d rows, got %d", c.rows, len(rows))
			}
			if c.row0RuneLen != rows[0].runeLen {
				t.Errorf("row 0 runeLen = %d, want %d", rows[0].runeLen, c.row0RuneLen)
			}
			if c.row1Start != 0 && rows[1].startCol != c.row1Start {
				t.Errorf("row 1 startCol = %d, want %d", rows[1].startCol, c.row1Start)
			}
		})
	}
}

func TestEditorRenderWrapsLongLine(t *testing.T) {
	e := NewEditor(20, 24)
	for _, r := range "the quick brown fox jumps" {
		e.InsertText(string(r))
	}
	lines := e.Render(20)
	plain := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(plain, "the quick brown") {
		t.Errorf("expected wrapped content, got:\n%s", plain)
	}
	contentLines := 0
	for _, l := range lines {
		stripped := StripAnsi(l)
		if !strings.Contains(stripped, "─") {
			contentLines++
		}
	}
	if contentLines < 2 {
		t.Errorf("expected at least 2 content lines for wrapped text, got %d", contentLines)
	}
}

func TestEditorVisualRowNavigation(t *testing.T) {
	e := NewEditor(15, 24)
	for _, r := range "hello world abcde" {
		e.InsertText(string(r))
	}
	if e.cursorLine != 0 {
		t.Fatalf("cursorLine = %d, want 0", e.cursorLine)
	}

	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})
	if e.cursorLine != 0 {
		t.Errorf("after Up: cursorLine = %d, want 0", e.cursorLine)
	}
	if e.cursorCol >= 17 {
		t.Errorf("after Up: cursorCol = %d, should be less than 17", e.cursorCol)
	}

	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	if e.cursorLine != 0 {
		t.Errorf("after Down: cursorLine = %d, want 0", e.cursorLine)
	}
}

func TestEditorWrappedScrolling(t *testing.T) {
	e := NewEditor(10, 10)
	for i := 0; i < 5; i++ {
		if i > 0 {
			e.InsertText("\n")
		}
		for _, r := range "abcdefghijklmno" {
			e.InsertText(string(r))
		}
	}
	lines := e.Render(10)
	if len(lines) < 2 {
		t.Errorf("expected at least 2 lines (borders), got %d", len(lines))
	}
	first := StripAnsi(lines[0])
	if !strings.Contains(first, "─") {
		t.Errorf("first line should be border, got %q", first)
	}
}
