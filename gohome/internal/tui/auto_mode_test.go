package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestAutoToggles(t *testing.T) {
	for name, toggle := range map[string]func(*Model){
		"/auto":     func(m *Model) { m.handleSlashCommand("/auto") },
		"Shift+Tab": func(m *Model) { m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}) },
	} {
		m := New(nil, "")
		m.SetYolo(true)
		var got []bool
		m.SetSlashCallbacks(SlashCallbacks{Auto: func(v bool) { got = append(got, v) }})
		toggle(m)
		if !m.auto || m.yolo || m.statusMsg != "AUTO mode ON" {
			t.Errorf("%s: auto=%v yolo=%v status=%q", name, m.auto, m.yolo, m.statusMsg)
		}
		toggle(m)
		if m.auto || m.yolo || m.statusMsg != "AUTO mode OFF" {
			t.Errorf("%s again: auto=%v yolo=%v status=%q", name, m.auto, m.yolo, m.statusMsg)
		}
		if !slices.Equal(got, []bool{true, false}) {
			t.Errorf("%s: callback values: %v", name, got)
		}
	}
}

func TestSlashYoloClearsAuto(t *testing.T) {
	m := New(nil, "")
	m.SetAuto(true)
	m.handleSlashCommand("/yolo")
	if !m.Yolo() || m.auto {
		t.Errorf("after /yolo on: auto=%v yolo=%v", m.auto, m.Yolo())
	}
	m.handleSlashCommand("/yolo")
	if m.Yolo() || m.auto {
		t.Errorf("after /yolo off: auto=%v yolo=%v", m.auto, m.Yolo())
	}
}

func TestStatusBarAuto(t *testing.T) {
	m := New(nil, "")
	m.SetAuto(true)
	bar := m.statusBar()
	if !strings.Contains(bar, "[AUTO]") || strings.Contains(bar, "[YOLO]") {
		t.Errorf("status bar: %q", bar)
	}
}
