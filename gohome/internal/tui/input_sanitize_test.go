package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const rawInput = "a\x1b[31mred\x1b]0;title\x07b\u202ec"

func assertNoRawInput(t *testing.T, out string) {
	t.Helper()
	out = strings.ReplaceAll(out, "\x1b[7m", "")
	out = strings.ReplaceAll(out, "\x1b[0m", "")
	if strings.Contains(out, "\x1b[31m") || strings.Contains(out, "\x1b]") ||
		strings.Contains(out, "\x07") || strings.ContainsRune(out, 0x202e) {
		t.Errorf("render holds raw control characters: %q", out)
	}
}

func TestEditorRenderSanitizesText(t *testing.T) {
	e := NewEditor(80, 40)
	e.InsertText(rawInput)
	assertNoRawInput(t, strings.Join(e.Render(80), "\n"))
	if shown := editorText(e); e.Value() != shown {
		t.Errorf("Value = %q, shown %q", e.Value(), shown)
	}
}

func TestEditorRenderSanitizesWithCursorInside(t *testing.T) {
	e := NewEditor(80, 40)
	e.InsertText(rawInput)
	for i := 0; i < len([]rune(rawInput)); i++ {
		e.HandleInput(tea.KeyPressMsg{Code: tea.KeyLeft})
		assertNoRawInput(t, strings.Join(e.Render(80), "\n"))
	}
}

func TestChatUserEntrySanitized(t *testing.T) {
	entries := []TimelineEntry{{Kind: KindUser, Text: rawInput}}
	c := NewChat(&entries, 20)
	out := strings.Join(c.Render(80), "\n")
	if strings.Contains(out, "\x1b[31m") || strings.Contains(out, "\x1b]") || strings.ContainsRune(out, 0x202e) {
		t.Errorf("user entry holds raw control characters: %q", out)
	}
	if !strings.Contains(StripAnsi(out), "aredbc") {
		t.Errorf("user entry text missing: %q", StripAnsi(out))
	}
}

func TestPendingMessagesSanitized(t *testing.T) {
	msgs := []string{rawInput}
	out := strings.Join(renderPending(80, "", msgs), "\n")
	if strings.Contains(out, "\x1b[31m") || strings.Contains(out, "\x1b]") || strings.ContainsRune(out, 0x202e) {
		t.Errorf("queued message holds raw control characters: %q", out)
	}
}
