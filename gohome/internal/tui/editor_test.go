package tui

import (
	"slices"
	"strconv"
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

func recallEditor(t *testing.T) *EditorComponent {
	t.Helper()
	e := NewEditor(80, 24)
	e.AddHistory("older")
	e.AddHistory("second line\nsecond prompt")
	e.HistoryPrev()
	if got := e.Value(); got != "second line\nsecond prompt" {
		t.Fatalf("setup: recalled %q", got)
	}
	return e
}

func TestEditOfRecalledPromptIsTheDraft(t *testing.T) {
	left := tea.KeyPressMsg{Code: tea.KeyLeft}
	home := tea.KeyPressMsg{Code: tea.KeyHome}
	for _, tt := range []struct {
		name string
		keys []tea.KeyPressMsg
		want string
	}{
		{"backspace", []tea.KeyPressMsg{{Code: tea.KeyBackspace}}, "second line\nsecond promp"},
		{"backspace joins lines", []tea.KeyPressMsg{home, {Code: tea.KeyBackspace}}, "second linesecond prompt"},
		{"delete", []tea.KeyPressMsg{left, {Code: tea.KeyDelete}}, "second line\nsecond promp"},
		{"delete joins lines", []tea.KeyPressMsg{home, left, {Code: tea.KeyDelete}}, "second linesecond prompt"},
		{"ctrl+k", []tea.KeyPressMsg{left, {Code: 'k', Mod: tea.ModCtrl}}, "second line\nsecond promp"},
		{"ctrl+u", []tea.KeyPressMsg{left, {Code: 'u', Mod: tea.ModCtrl}}, "second line\nt"},
		{"typing", []tea.KeyPressMsg{{Code: 'x', Text: "x"}}, "second line\nsecond promptx"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := recallEditor(t)
			for _, k := range tt.keys {
				e.HandleInput(k)
			}
			e.HistoryNext()
			if got := e.Value(); got != tt.want {
				t.Fatalf("after Next: %q, want %q", got, tt.want)
			}
			e.HistoryPrev()
			if got := e.Value(); got != "second line\nsecond prompt" {
				t.Errorf("after Prev: %q, want the newest prompt", got)
			}
			e.HistoryNext()
			if got := e.Value(); got != tt.want {
				t.Errorf("draft = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSetValueWhileBrowsingIsTheDraft(t *testing.T) {
	e := recallEditor(t)
	e.SetValue("put back")
	e.HistoryNext()
	if got := e.Value(); got != "put back" {
		t.Errorf("after Next: %q, want the new text", got)
	}
}

func TestKeysThatChangeNothingKeepBrowsing(t *testing.T) {
	for _, keys := range [][]tea.KeyPressMsg{
		{{Code: tea.KeyLeft}},
		{{Code: tea.KeyHome}},
		{{Code: tea.KeyUp}},
		{{Code: tea.KeyDelete}},
		{{Code: 'k', Mod: tea.ModCtrl}},
		{{Code: tea.KeyHome}, {Code: 'u', Mod: tea.ModCtrl}},
		{{Code: tea.KeyUp}, {Code: tea.KeyHome}, {Code: tea.KeyBackspace}},
	} {
		e := recallEditor(t)
		for _, k := range keys {
			e.HandleInput(k)
		}
		e.HistoryPrev()
		if got := e.Value(); got != "older" {
			t.Errorf("%v: Prev = %q, want older", keys, got)
		}
	}
}

func editorRows(e *EditorComponent, width int) []string {
	lines := e.Render(width)
	rows := make([]string, 0, len(lines))
	for _, l := range lines[1 : len(lines)-1] {
		rows = append(rows, strings.TrimSpace(StripAnsi(l)))
	}
	return rows
}

func numberedLines(n int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = strconv.Itoa(i + 1)
	}
	return strings.Join(lines, "\n")
}

func TestEditorUsesFreeRows(t *testing.T) {
	t.Run("lines deleted", func(t *testing.T) {
		e := NewEditor(20, 10)
		e.SetValue(numberedLines(12))
		e.Render(20)
		for e.Value() != numberedLines(6) {
			e.HandleInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
			e.Render(20)
		}
		if got, want := editorRows(e, 20), []string{"4", "5", "6"}; !slices.Equal(got, want) {
			t.Errorf("rows = %q, want %q", got, want)
		}
	})
	t.Run("ctrl+u after a paste", func(t *testing.T) {
		e := NewEditor(20, 10)
		e.SetValue("1\n2\n")
		e.InsertText(strings.Repeat("word ", 40))
		e.Render(20)
		e.HandleInput(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		if got, want := editorRows(e, 20), []string{"1", "2", ""}; !slices.Equal(got, want) {
			t.Errorf("rows = %q, want %q", got, want)
		}
	})
	t.Run("higher window", func(t *testing.T) {
		e := NewEditor(20, 10)
		e.SetValue(numberedLines(12))
		e.Render(20)
		e.SetTermHeight(20)
		if got, want := editorRows(e, 20), []string{"7", "8", "9", "10", "11", "12"}; !slices.Equal(got, want) {
			t.Errorf("rows = %q, want %q", got, want)
		}
	})
	t.Run("wider window", func(t *testing.T) {
		e := NewEditor(11, 10)
		e.SetValue("1\n2\naaaaaaaaa bbbbbbbbb ccccccccc")
		e.Render(11)
		if got, want := editorRows(e, 80), []string{"1", "2", "aaaaaaaaa bbbbbbbbb ccccccccc"}; !slices.Equal(got, want) {
			t.Errorf("rows = %q, want %q", got, want)
		}
	})
	t.Run("cursor at the top stays in view", func(t *testing.T) {
		e := NewEditor(20, 10)
		e.SetValue(numberedLines(12))
		for range 11 {
			e.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})
		}
		if got, want := editorRows(e, 20), []string{"1", "2", "3"}; !slices.Equal(got, want) {
			t.Errorf("rows = %q, want %q", got, want)
		}
	})
}
