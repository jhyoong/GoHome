package tui_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestTokensOverlayShowsUsage(t *testing.T) {
	m := newSized()
	m.SetContextWindow(10000)
	m = sendEv(m, "main", agent.Event{Kind: agent.EventUsageUpdated, Usage: &common.Usage{
		InputTokens:      1234,
		OutputTokens:     567,
		CacheReadTokens:  89,
		CacheWriteTokens: 10,
	}})

	m = typeAndEnter(m, "/tokens")
	for _, want := range []string{"Input tokens", "1234", "567", "1900"} {
		requireView(t, m, want)
	}

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	requireNoView(t, m, "Input tokens")
}
