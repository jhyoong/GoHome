package tui

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func sendUsage(m *Model, id string, total int) {
	m.Update(AgentEventMsg{SessionID: id, Ev: agent.Event{
		Kind: agent.EventUsageUpdated, SessionID: id, Usage: &common.Usage{InputTokens: total},
	}})
}

func TestContextNoticeUsesConfiguredPercent(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetContextWindow(1000)
	m.SetSettings(config.Settings{ContextWarnPct: 0.6, ContextCritPct: 0.9})
	sendUsage(m, "main", 650)
	got := m.notificationLine()
	if !strings.Contains(got, "60%") || strings.Contains(got, "80%") {
		t.Errorf("notice = %q, want the configured 60%%", got)
	}
}

func TestContextNoticeClearedOnCompaction(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetContextWindow(1000)
	sendUsage(m, "main", 850)
	if m.notificationLine() == "" {
		t.Fatal("expected a context notice")
	}
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventCompacted, SessionID: "main", CompactBefore: 850, CompactAfter: 100}})
	if got := m.notificationLine(); got != "" {
		t.Errorf("notice after compaction = %q, want empty", got)
	}
}

func TestContextNoticeClearedOnSessionSwap(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetContextWindow(1000)
	sendUsage(m, "main", 850)
	m.dropOtherSessions("next")
	if got := m.notificationLine(); got != "" {
		t.Errorf("notice after session swap = %q, want empty", got)
	}
}

func TestSubagentUsageDoesNotSetContextNotice(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetContextWindow(1000)
	addChild(m, "c1", "task", false, "done")
	sendUsage(m, "c1", 950)
	if got := m.notificationLine(); got != "" {
		t.Errorf("notice from subagent usage = %q, want empty", got)
	}
}

// The status bar and /tokens show the size after compaction at once, not only
// after the next request. The event counts only the messages that the summary
// replaced, so the rest (system prompt, tools, recent messages) stays.
func TestCompactionUpdatesUsage(t *testing.T) {
	for _, c := range []struct {
		name                       string
		used, before, after, wants int
	}{
		{"the saving is taken off", 3029, 1116, 107, 2020},
		{"no usage reported", 0, 1116, 107, 0},
		{"an estimate larger than the usage", 900, 1116, 107, 107},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := sizedModel(80, 24)
			sendUsage(m, "main", c.used)
			m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventCompacted, SessionID: "main", CompactBefore: c.before, CompactAfter: c.after}})
			if got := m.sessions["main"].Usage.Total(); got != c.wants {
				t.Errorf("usage after compaction = %d, want %d", got, c.wants)
			}
		})
	}
}
