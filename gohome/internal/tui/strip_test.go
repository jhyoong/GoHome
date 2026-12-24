package tui_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// Ctrl+Right moves focus to a sub-session registered by EventSessionStarted.
func TestFocusCyclingCtrlRight(t *testing.T) {
	m := sendEv(sizedModel(120, 24), "sub-1", agent.Event{Kind: agent.EventSessionStarted})
	requireView(t, m, "◐ a subagent")

	// Cycle focus forward (main -> sub-1).
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	if m.Focused() != "sub-1" {
		t.Errorf("expected focused session to be %q, got %q", "sub-1", m.Focused())
	}
}

// Ctrl+Left moves focus backward, wrapping from "main" to the last session.
func TestFocusCyclingCtrlLeft(t *testing.T) {
	m := sizedModel(120, 24)
	m = sendEv(m, "sub-1", agent.Event{Kind: agent.EventSessionStarted})
	m = sendEv(m, "sub-2", agent.Event{Kind: agent.EventSessionStarted})
	requireView(t, m, "◐ a subagent   ◐ a subagent")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModCtrl})
	if m.Focused() != "sub-2" {
		t.Errorf("expected focused session to be %q after Ctrl+Left, got %q", "sub-2", m.Focused())
	}
}
