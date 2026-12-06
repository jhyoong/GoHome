package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

var cacheUsage = common.Usage{InputTokens: 100, OutputTokens: 50, CacheReadTokens: 1000, CacheWriteTokens: 10}

func TestContextTokensIncludesCache(t *testing.T) {
	if got := contextTokens(cacheUsage); got != 1160 {
		t.Fatalf("got %d", got)
	}
}

func TestStatusBarCountsCacheTokens(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	m.SetContextWindow(10000)
	u := cacheUsage
	m.handleAgentEvent(agentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventUsageUpdated, Usage: &u}})
	if bar := m.statusBar(); !strings.Contains(bar, "1.2k/10.0k (11%)") {
		t.Fatalf("status bar %q", bar)
	}
}

func TestTotalTokensAccumulate(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	u := cacheUsage
	for range 2 {
		m.handleAgentEvent(agentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventUsageUpdated, Usage: &u}})
	}
	sv := m.sessions["main"]
	if sv.TotalTokens != 2320 || sv.Usage != cacheUsage {
		t.Fatalf("total %d usage %+v", sv.TotalTokens, sv.Usage)
	}
}

func TestSessionStartEndTimes(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	m.handleAgentEvent(agentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSessionStarted, SessionID: "c1"}})
	m.handleAgentEvent(agentEventMsg{SessionID: "c1", Ev: agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"}})
	sv := m.sessions["c1"]
	if sv.StartedAt.IsZero() || sv.EndedAt.IsZero() || sv.EndReason != "done" {
		t.Fatalf("%+v", sv)
	}
}
