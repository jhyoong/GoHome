package tui

import (
	"strings"
	"testing"
)

func TestSlashSystemPrompt_NotConfigured(t *testing.T) {
	m := New(nil, "")
	m.handleSlashCommand("/systemprompt")
	if m.activeModal != nil {
		t.Error("overlay opened without a callback")
	}
	if m.statusMsg != "/systemprompt: not configured" {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}
}

func TestSlashSystemPrompt_OpensOverlay(t *testing.T) {
	m := New(nil, "")
	m.SetSlashCallbacks(SlashCallbacks{SystemPrompt: func() string {
		return "[identity: custom]\nYou are a test agent.\n\n[append: not set]"
	}})
	m.handleSlashCommand("/systemprompt")
	ho, ok := m.activeModal.(*HelpOverlay)
	if !ok {
		t.Fatalf("activeModal = %T, want *HelpOverlay", m.activeModal)
	}
	ho.SetMaxH(40)
	joined := strings.Join(ho.Render(80), "\n")
	if !strings.Contains(joined, "[identity: custom]\nYou are a test agent.") {
		t.Errorf("overlay text:\n%s", joined)
	}
}

func TestTextOverlay_WrapsLongLines(t *testing.T) {
	o := NewTextOverlay(strings.Repeat("word ", 30), func() {})
	o.SetMaxH(40)
	for _, l := range strings.Split(strings.Join(o.Render(20), "\n"), "\n") {
		if VisualWidth(l) > 20 && !strings.HasPrefix(l, "Esc to close") {
			t.Errorf("line wider than 20: %q", l)
		}
	}
}

func TestSlashSystemPrompt_Completes(t *testing.T) {
	if got := slashComplete("/sys", nil); len(got) != 1 || got[0] != "/systemprompt" {
		t.Errorf("slashComplete(/sys) = %v", got)
	}
}
