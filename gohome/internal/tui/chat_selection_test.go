package tui

import (
	"strings"
	"testing"
)

func TestChat_SelectionBand(t *testing.T) {
	withTrueColor(t)
	tl := []TimelineEntry{
		{Kind: KindAssistant, Text: "intro"},
		{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: fiveLines, Status: "success"},
		{Kind: KindAssistant, Text: "outro"},
	}
	c := &ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 0, cursor: 1}
	seq, _, _ := strings.Cut(tlTheme.SelectionBand.Render("x"), "x")
	sel := c.entryLineCount(&tl[1], 60)
	lines := c.Render(60)
	// Layout: intro, blank, tool lines, blank, outro.
	for i, l := range lines {
		inTool := i >= 2 && i < 2+sel
		if inTool {
			if !strings.HasPrefix(l, seq) {
				t.Errorf("selected line %d lacks band: %q", i, l)
			}
			if w := VisualWidth(StripAnsi(l)); w != 60 {
				t.Errorf("selected line %d width = %d, want 60", i, w)
			}
		} else if strings.Contains(l, seq) {
			t.Errorf("unselected line %d has band: %q", i, l)
		}
	}
	if !strings.HasPrefix(StripAnsi(lines[2]), "› ● shell") {
		t.Errorf("selected header = %q", StripAnsi(lines[2]))
	}
}

func TestChat_SelectionUserPrompt(t *testing.T) {
	withTrueColor(t)
	tl := []TimelineEntry{{Kind: KindUser, Text: "hello"}}
	c := &ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 0, cursor: 0}
	seq, _, _ := strings.Cut(tlTheme.SelectionBand.Render("x"), "x")
	lines := c.Render(40)
	if !strings.HasPrefix(StripAnsi(lines[0]), "› > hello") {
		t.Errorf("line 0 = %q", StripAnsi(lines[0]))
	}
	if strings.Contains(lines[0], seq) {
		t.Errorf("user prompt got selection band: %q", lines[0])
	}
}
