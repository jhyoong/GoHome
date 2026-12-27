package tui_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

func TestAgentEventThinkingDelta(t *testing.T) {
	m := newSized()
	m.StartRunForTest()
	m = sendEv(m, "main", agent.Event{Kind: agent.EventThinkingDelta, ThinkingDelta: "reasoning about\nthe problem"})
	requireView(t, m, "Thinking ·")
	requireView(t, m, "the problem")
}

func TestFileSearchResultMsgShowsPopup(t *testing.T) {
	m := typeKeys(newSized(), "@mod")
	m = apply(m, tui.FileSearchResultMsg{
		Query:   "mod",
		Results: []tui.ScoredResult{{Path: "go.mod", Score: 0}, {Path: "internal/tui/model.go", Score: 50}},
	})
	requireView(t, m, "model.go")
	requireView(t, m, "go.mod")
}

func TestViewportScrollback(t *testing.T) {
	m := newSized()
	for _, text := range []string{"alpha", "beta", "gamma", "delta", "epsilon"} {
		m = sendEv(m, "main", agent.Event{Kind: agent.EventTokenDelta, TextDelta: text + "\n"})
	}
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	requireView(t, m, "epsilon")
}
