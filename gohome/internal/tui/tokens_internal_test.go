package tui

import (
	"strings"
	"testing"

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
	m := sizedModel(120, 24)
	m.SetContextWindow(10000)
	u := cacheUsage
	m.handleAgentEvent(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventUsageUpdated, Usage: &u}})
	if bar := m.statusBar(); !strings.Contains(bar, "1.2k/10.0k (11%)") {
		t.Fatalf("status bar %q", bar)
	}
}

// Each request re-sends the whole history, so the latest usage replaces the
// earlier one instead of adding to it.
func TestUsageUpdateKeepsLatest(t *testing.T) {
	m := sizedModel(120, 24)
	first := common.Usage{InputTokens: 5000, OutputTokens: 100}
	second := cacheUsage
	for _, u := range []*common.Usage{&first, &second} {
		m.handleAgentEvent(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventUsageUpdated, Usage: u}})
	}
	if sv := m.sessions["main"]; sv.Usage != cacheUsage {
		t.Fatalf("usage %+v, want %+v", sv.Usage, cacheUsage)
	}
}

func TestSessionStartEndTimes(t *testing.T) {
	m := sizedModel(120, 24)
	m.handleAgentEvent(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSessionStarted, SessionID: "c1"}})
	m.handleAgentEvent(AgentEventMsg{SessionID: "c1", Ev: agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"}})
	sv := m.sessions["c1"]
	if sv.StartedAt.IsZero() || sv.EndedAt.IsZero() || sv.EndReason != "done" {
		t.Fatalf("%+v", sv)
	}
}
