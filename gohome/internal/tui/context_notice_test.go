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

func TestContextNoticeKeepsTheCriticalLevel(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetContextWindow(100_000)
	for _, used := range []int{97_000, 98_000} {
		sendUsage(m, "main", used)
		if got := m.notificationLine(); !strings.Contains(got, "near limit") {
			t.Errorf("notice at %d = %q, want near limit", used, got)
		}
	}
}

func TestContextNoticeFollowsTheModel(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetActiveModel("small", "s", 100_000)
	sendUsage(m, "main", 85_000)
	for _, c := range []struct {
		window int
		want   string
	}{
		{1_000_000, ""},
		{100_000, "80% full"},
		{88_000, "near limit"},
	} {
		m.SetActiveModel("next", "n", c.window)
		got := m.notificationLine()
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("window %d: notice = %q, want %q", c.window, got, c.want)
		}
	}
}

func TestContextNoticeOnResumeButNotInTheViewer(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetContextWindow(1000)
	usage := common.Usage{InputTokens: 850}
	m.SetSessionUsage("main", usage)
	if got := m.notificationLine(); !strings.Contains(got, "80% full") {
		t.Errorf("notice after resume = %q, want 80%% full", got)
	}
	st := runningStatus(longHistory(1))
	st.Usage = usage
	v, _ := viewerModel(t, st)
	v.SetContextWindow(1000)
	if got := v.notificationLine(); got != "" {
		t.Errorf("notice in the viewer = %q, want empty", got)
	}
}
