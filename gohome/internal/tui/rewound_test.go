package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

func submit(m *Model, text string) {
	typeRunes(m, text)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
}

func rewind(m *Model, text string) {
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventRewound, SessionID: "main", RewoundText: text,
	}})
}

func TestCancelCommandKeepsUnsentMessages(t *testing.T) {
	m := startStreaming(t)
	submit(m, "fix it")
	submit(m, "/cancel")
	if got := m.editor.Value(); got != "fix it" {
		t.Errorf("editor = %q, want %q", got, "fix it")
	}
}

func TestRewoundCutsTimelineAndRestoresMessage(t *testing.T) {
	m := startStreaming(t)
	main := m.sessions["main"]
	submit(m, "fix it")
	submit(m, "/cancel")

	rewind(m, "do the task")

	if len(main.Timeline) != 0 {
		t.Errorf("timeline = %+v, want empty as before the message", main.Timeline)
	}
	if got, want := m.editor.Value(), "do the task\nfix it"; got != want {
		t.Errorf("editor = %q, want %q", got, want)
	}
	if m.statusMsg != rewoundMsg {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, rewoundMsg)
	}
	if m.cursor >= len(main.Timeline) {
		t.Errorf("cursor = %d, past the end of the timeline", m.cursor)
	}
}

func TestRewoundKeepsEarlierRuns(t *testing.T) {
	m := startStreaming(t)
	main := m.sessions["main"]
	sendEvent(m, "main", agent.EventRunDone)
	before := len(main.Timeline)

	submit(m, "second")
	m.cancelRun()
	rewind(m, "second")

	if len(main.Timeline) != before || main.Timeline[0].Text != "do the task" {
		t.Errorf("timeline = %+v, want the %d entries of the first run", main.Timeline, before)
	}
}

func TestRewoundAfterNextPromptKeepsIt(t *testing.T) {
	m := startStreaming(t)
	main := m.sessions["main"]
	m.cancelRun()
	submit(m, "something else")
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventTokenDelta, SessionID: "main", TextDelta: "late",
	}})

	rewind(m, "do the task")

	if len(main.Timeline) != 1 || main.Timeline[0].Text != "something else" {
		t.Errorf("timeline = %+v, want only the new prompt", main.Timeline)
	}
	if got := m.editor.Value(); got != "do the task" {
		t.Errorf("editor = %q, want the removed message", got)
	}
}
