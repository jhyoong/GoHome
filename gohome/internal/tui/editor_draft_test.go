package tui

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

const longDraft = "my long draft"

var backspace = tea.KeyPressMsg{Code: tea.KeyBackspace}

func draftModel(t *testing.T) *Model {
	t.Helper()
	m := startRun(t)
	m.editor.AddHistory("old")
	typeRunes(m, longDraft)
	pressKey(m, ctrlP)
	if got := m.editor.Value(); got != "old" {
		t.Fatalf("setup: recalled %q", got)
	}
	return m
}

func requireHistory(t *testing.T, m *Model, want ...string) {
	t.Helper()
	if got := m.editor.history.entries; !slices.Equal(got, want) {
		t.Errorf("history = %q, want %q", got, want)
	}
}

func TestDraftIsKeptWhenARecalledPromptChanges(t *testing.T) {
	m := draftModel(t)
	pressKey(m, backspace)
	pressKey(m, backspace)
	pressKey(m, ctrlN)
	if got := m.editor.Value(); got != "o" {
		t.Errorf("after Ctrl+N: %q", got)
	}
	requireHistory(t, m, "go", "old", longDraft)
	pressKey(m, ctrlP)
	if got := m.editor.Value(); got != longDraft {
		t.Errorf("after Ctrl+P: %q, want the draft", got)
	}
}

func TestDraftIsKeptWhenAMessageIsPutBack(t *testing.T) {
	m := draftModel(t)
	m.mainSession().PendingSteer = "unread"
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRunDone, SessionID: "main"}})
	if got := m.editor.Value(); got != "unread\nold" {
		t.Errorf("editor = %q", got)
	}
	pressKey(m, ctrlP)
	if got := m.editor.Value(); got != longDraft {
		t.Errorf("after Ctrl+P: %q, want the draft", got)
	}
}

func TestDraftIsInTheHistoryOnce(t *testing.T) {
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}

	t.Run("recalled prompt sent", func(t *testing.T) {
		m := draftModel(t)
		pressKey(m, enter)
		requireHistory(t, m, "go", longDraft, "old")
	})
	t.Run("saved draft recalled and sent", func(t *testing.T) {
		m := draftModel(t)
		pressKey(m, backspace)
		pressKey(m, ctrlP)
		pressKey(m, enter)
		requireHistory(t, m, "go", "old", "ol", longDraft)
	})
	t.Run("back at the draft", func(t *testing.T) {
		m := draftModel(t)
		pressKey(m, ctrlN)
		typeRunes(m, "s")
		requireHistory(t, m, "go", "old")
		pressKey(m, enter)
		requireHistory(t, m, "go", "old", longDraft+"s")
	})
	t.Run("blank draft", func(t *testing.T) {
		m := startRun(t)
		typeRunes(m, "  ")
		pressKey(m, ctrlP)
		pressKey(m, backspace)
		requireHistory(t, m, "go")
	})
}
