package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func TestTokensOverlay_Render(t *testing.T) {
	usage := common.Usage{
		InputTokens:      1234,
		OutputTokens:     567,
		CacheReadTokens:  89,
		CacheWriteTokens: 10,
	}
	sv := &SessionView{ID: "main", Usage: usage}
	overlay := NewTokensOverlay(sv, "claude-3-5-sonnet", 10000, func() {})
	lines := overlay.Render(80)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "1234") {
		t.Fatal("expected input tokens in render output")
	}
	if !strings.Contains(joined, "567") {
		t.Fatal("expected output tokens in render output")
	}
	if !strings.Contains(joined, "1900") {
		t.Fatal("expected total in render output")
	}
}

func TestTokensOverlay_EscCloses(t *testing.T) {
	closed := false
	sv := &SessionView{ID: "main"}
	overlay := NewTokensOverlay(sv, "test", 10000, func() { closed = true })
	overlay.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !closed {
		t.Fatal("expected Esc to trigger close callback")
	}
}

func TestTokensOverlay_OtherKeysIgnored(t *testing.T) {
	closed := false
	sv := &SessionView{ID: "main"}
	overlay := NewTokensOverlay(sv, "test", 10000, func() { closed = true })
	overlay.HandleInput(tuitest.Text("x"))
	if closed {
		t.Fatal("expected non-Esc key to not trigger close")
	}
}
