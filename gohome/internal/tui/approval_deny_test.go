package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

func recvDecision(t *testing.T, ch chan guard.ApprovalDecision) guard.ApprovalDecision {
	t.Helper()
	select {
	case d := <-ch:
		return d
	default:
		t.Fatal("no decision sent")
		return guard.ApprovalDecision{}
	}
}

func TestApproval_Key5DenyContinue(t *testing.T) {
	m := newSudoTestModel()
	ch := sendShellReq(m, "git status; echo x", "", false)
	typeRunes(m, "5")
	if d := recvDecision(t, ch); d.Outcome != guard.DenyContinue {
		t.Errorf("outcome = %v, want DenyContinue", d.Outcome)
	}
}

func TestApproval_DownToFifthThenEnter(t *testing.T) {
	m := newSudoTestModel()
	ch := sendShellReq(m, "git status; echo x", "", false)
	for range 6 {
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if m.activeApproval.selected != 4 {
		t.Fatalf("selected = %d, want 4", m.activeApproval.selected)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if d := recvDecision(t, ch); d.Outcome != guard.DenyContinue {
		t.Errorf("outcome = %v, want DenyContinue", d.Outcome)
	}
}

func TestApproval_EscAndKeys3And4(t *testing.T) {
	m := newSudoTestModel()
	ch := sendShellReq(m, "git status; echo x", "", false)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if d := recvDecision(t, ch); d.Outcome != guard.Deny {
		t.Errorf("esc outcome = %v, want Deny", d.Outcome)
	}
	ch = sendShellReq(m, "git status; echo x", "", false)
	typeRunes(m, "3")
	if d := recvDecision(t, ch); d.Outcome != guard.Deny {
		t.Errorf("3 outcome = %v, want Deny", d.Outcome)
	}
	ch = sendShellReq(m, "git status; echo x", "", false)
	typeRunes(m, "4")
	requireNoReply(t, ch)
	if !m.activeApproval.steering {
		t.Error("key 4 should start steering")
	}
}

func TestApproval_MenuLabels(t *testing.T) {
	m := newSudoTestModel()
	sendShellReq(m, "git status; echo x", "", false)
	checkOrder := func(out string) {
		t.Helper()
		last := -1
		for _, l := range []string{"[3] Deny and stop", "[4] Deny and steer", "[5] Deny and continue"} {
			i := strings.Index(out, l)
			if i < 0 || i < last {
				t.Fatalf("label %q missing or out of order:\n%s", l, out)
			}
			last = i
		}
	}
	checkOrder(renderActiveApproval(m))
	typeRunes(m, "e")
	checkOrder(renderActiveApproval(m))
}

func TestApproval_ConfigWrite(t *testing.T) {
	m := newSudoTestModel()
	ch := make(chan guard.ApprovalDecision, 1)
	m.Update(ApprovalReqMsg{
		Req: guard.ApprovalRequest{
			SessionID:   "main",
			Tool:        "write",
			Input:       []byte(`{"path":"/home/u/.gohome/settings.json","content":"{}"}`),
			ConfigWrite: true,
		},
		Reply: ch,
	})
	out := renderActiveApproval(m)
	if !strings.Contains(out, "[2] Allow always  (not for gohome config files)") {
		t.Errorf("config write label missing:\n%s", out)
	}
	typeRunes(m, "2")
	requireNoReply(t, ch)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireNoReply(t, ch)
}

func TestApproval_PatternEditValidates(t *testing.T) {
	m := newSudoTestModel()
	sendShellReq(m, "python -m pytest", "", false)
	typeRunes(m, "e")
	m.activeApproval.patternInput.SetValue("^bash")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.activeApproval.editing || m.activeApproval.patternErr == "" {
		t.Fatalf("^bash should stay in edit mode with an error: editing=%v err=%q",
			m.activeApproval.editing, m.activeApproval.patternErr)
	}
	m.activeApproval.patternInput.SetValue("^python -m pytest")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.activeApproval.editing {
		t.Fatalf("pattern should be accepted, err=%q", m.activeApproval.patternErr)
	}
	out := renderActiveApproval(m)
	if !strings.Contains(out, "Warning: this rule lets python run code from its arguments") {
		t.Errorf("warning missing:\n%s", out)
	}
}
