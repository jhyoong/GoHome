package tui

import (
	"slices"
	"strings"
	"testing"
)

func collapsedTool(result string) TimelineEntry {
	return TimelineEntry{Kind: KindTool, ToolName: "shell", Text: `{"command":"x"}`, ToolResult: result, Status: "success"}
}

func collapsedBody(t *testing.T, result string, width int) (rows []string, hint string) {
	t.Helper()
	body := stripAll(renderOne(collapsedTool(result), width))[1:]
	for i, l := range body {
		if VisualWidth(l) > width {
			t.Errorf("width %d: row %q is too wide", width, l)
		}
		body[i] = string([]rune(l)[min(6, len([]rune(l))):])
	}
	if n := len(body); n > 0 && strings.Contains(body[n-1], "enter to expand") {
		return body[:n-1], body[n-1]
	}
	return body, ""
}

func TestCollapsedPreviewIsAtMostThreeRows(t *testing.T) {
	long := strings.Repeat("x", 2000)
	for name, result := range map[string]string{
		"two long lines":        long + "\n" + long,
		"one long line":         long,
		"long line, then short": long + "\nexit status 1",
		"many lines":            strings.Repeat("some words in a line of output\n", 50),
		"words":                 strings.Repeat("word ", 40),
		"three rows of words":   strings.Repeat("word ", 20),
		"wide":                  strings.Repeat("世界", 500),
		"wide, short":           "世界世界世界世界世界",
		"tabs":                  strings.Repeat("a\tb\t", 500),
		"tabs, short":           "a\tb\tc\td\te",
		"indent":                "if x {\n\t\t" + strings.Repeat("call() ", 30) + "\n}",
		"gap of spaces":         "name" + strings.Repeat(" ", 300) + "value",
		"blank lines":           "a\n\n\nb",
		"two short lines":       "one\ntwo",
		"one word":              "ok",
	} {
		t.Run(name, func(t *testing.T) {
			for width := 21; width <= 130; width++ {
				rows, hint := collapsedBody(t, result, width)
				if len(rows) > 3 {
					t.Fatalf("width %d: %d rows", width, len(rows))
				}
				full := wrapKeepIndent(strings.TrimSpace(result), width-6)
				if hidden := len(full) > 3; hidden != (hint != "") {
					t.Errorf("width %d: %d rows in full, hint %q", width, len(full), hint)
				} else if !hidden && !slices.Equal(rows, full) {
					t.Errorf("width %d: rows %q, want %q", width, rows, full)
				}
			}
			for width := 7; width < 21; width++ {
				if n := len(renderOne(collapsedTool(result), width)); n > 5 {
					t.Errorf("width %d: %d rows with header and hint", width, n)
				}
			}
		})
	}
}

func TestCollapsedPreviewSaysWhatIsHidden(t *testing.T) {
	long := strings.Repeat("x", 400)
	for _, c := range []struct{ result, hint string }{
		{fiveLines, "+2 earlier lines (enter to expand)"},
		{long, "long line cut (enter to expand)"},
		{fiveLines + "\n" + long, "+3 earlier lines, long line cut (enter to expand)"},
	} {
		if _, hint := collapsedBody(t, c.result, 80); hint != c.hint {
			t.Errorf("hint = %q, want %q", hint, c.hint)
		}
		if _, hint := collapsedBody(t, c.result, 30); hint != "enter to expand" {
			t.Errorf("narrow: hint = %q", hint)
		}
	}
}

func TestCollapsedPreviewShowsStartOfLongLine(t *testing.T) {
	rows, _ := collapsedBody(t, "exit status 1\nError: "+strings.Repeat("x", 400), 40)
	if len(rows) != 3 || rows[0] != "exit status 1" || !strings.HasPrefix(rows[1], "Error:") {
		t.Fatalf("rows = %q", rows)
	}
	if !strings.HasSuffix(rows[2], "x…") {
		t.Errorf("the cut line has no mark: %q", rows[2])
	}
}

func TestOneLineErrorIsReadableWhileCollapsed(t *testing.T) {
	msg := "edit: old_string not found in internal/tui/chat.go: read the file again and copy the text exactly as it is, with its indentation"
	e := collapsedTool(msg)
	e.Status = "error"
	lines := stripAll(renderOne(e, 60))
	var got []string
	for _, l := range lines[1:] {
		got = append(got, string([]rune(l)[6:]))
	}
	if strings.Join(got, " ") != msg {
		t.Errorf("got %q", got)
	}
}

func TestLineHeadStopsEarly(t *testing.T) {
	if got := lineHead(strings.Repeat("x", 20000), 90); len(got) != 91 {
		t.Errorf("read %d bytes of a long line, want 91", len(got))
	}
	if s := "a \t b"; lineHead(s, 2) != s {
		t.Error("spaces and tabs count as cells")
	}
}

func BenchmarkCollapsedLongLine(b *testing.B) {
	e := collapsedTool(strings.Repeat("x", 60000))
	for b.Loop() {
		renderToolEntry(&e, 120)
	}
}
