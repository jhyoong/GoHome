package tui_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// TestTokensOverlayShowsUsage opens the /tokens overlay and asserts the usage
// breakdown is rendered (including total); then presses Esc and asserts it closes.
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
	requireView(t, m, "Input tokens")
	// The total is 1234+567+89+10.
	requireView(t, m, "1900")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	requireNoView(t, m, "Input tokens")
}
