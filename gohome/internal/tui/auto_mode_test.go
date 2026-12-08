package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSlashAutoToggles(t *testing.T) {
	m := New(nil, "")
	m.handleSlashCommand("/auto")
	if !m.Auto() || m.statusMsg != "AUTO mode ON" {
		t.Fatalf("auto=%v status=%q", m.Auto(), m.statusMsg)
	}
	m.handleSlashCommand("/auto")
	if m.Auto() || m.statusMsg != "AUTO mode OFF" {
		t.Fatalf("auto=%v status=%q", m.Auto(), m.statusMsg)
	}
}

func TestSlashAutoClearsYolo(t *testing.T) {
	m := New(nil, "")
	m.SetYolo(true)
	m.handleSlashCommand("/auto")
	if !m.Auto() || m.Yolo() {
		t.Errorf("auto=%v yolo=%v", m.Auto(), m.Yolo())
	}
}

func TestSlashYoloClearsAuto(t *testing.T) {
	m := New(nil, "")
	m.SetAuto(true)
	m.handleSlashCommand("/yolo")
	if !m.Yolo() || m.Auto() {
		t.Errorf("after /yolo on: auto=%v yolo=%v", m.Auto(), m.Yolo())
	}
	m.handleSlashCommand("/yolo")
	if m.Yolo() || m.Auto() {
		t.Errorf("after /yolo off: auto=%v yolo=%v", m.Auto(), m.Yolo())
	}
}

func TestSlashAutoCallbackFires(t *testing.T) {
	m := New(nil, "")
	var got []bool
	m.SetAutoCallback(func(v bool) { got = append(got, v) })
	m.handleSlashCommand("/auto")
	m.handleSlashCommand("/auto")
	if len(got) != 2 || !got[0] || got[1] {
		t.Errorf("callback values: %v", got)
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

func TestSlashAutoInCommandList(t *testing.T) {
	found := false
	for _, c := range slashCommands {
		if c == "/auto" {
			found = true
		}
	}
	if !found {
		t.Error("/auto missing from slash command list")
	}
}

func TestShiftTabTogglesAuto(t *testing.T) {
	m := New(nil, "")
	m.SetYolo(true)
	var got []bool
	m.SetAutoCallback(func(v bool) { got = append(got, v) })
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if !m.Auto() || m.Yolo() || m.statusMsg != "AUTO mode ON" {
		t.Fatalf("auto=%v yolo=%v status=%q", m.Auto(), m.Yolo(), m.statusMsg)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.Auto() || m.statusMsg != "AUTO mode OFF" {
		t.Fatalf("auto=%v status=%q", m.Auto(), m.statusMsg)
	}
	if len(got) != 2 || !got[0] || got[1] {
		t.Errorf("callback values: %v", got)
	}
}
