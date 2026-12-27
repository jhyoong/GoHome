package tui_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var lsReq = guard.ApprovalRequest{
	SessionID: "main", Tool: "shell", Input: json.RawMessage(`{"command":"ls"}`), SuggestedPattern: "^ls",
}

func requireDecision(t *testing.T, ch chan guard.ApprovalDecision) guard.ApprovalDecision {
	t.Helper()
	select {
	case dec := <-ch:
		return dec
	default:
		t.Fatal("no decision sent")
		return guard.ApprovalDecision{}
	}
}

func TestApprovalOverlayShowsAndAllowOnce(t *testing.T) {
	tm := teatest.NewTestModel(t, tui.New(nil, ""), teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() { _ = tm.Quit() })

	ch := make(chan guard.ApprovalDecision, 1)
	tm.Send(tui.ApprovalReqOn(lsReq, ch))

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("$ ls"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))

	tm.Send(tuitest.Text("1"))

	select {
	case dec := <-ch:
		if dec.Outcome != guard.AllowOnce {
			t.Fatalf("expected AllowOnce, got %q", dec.Outcome)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AllowOnce decision")
	}
}

func TestApprovalKeys(t *testing.T) {
	enter, esc := tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyEsc}
	up, down := tea.KeyPressMsg{Code: tea.KeyUp}, tea.KeyPressMsg{Code: tea.KeyDown}
	for _, c := range []struct {
		name         string
		keys         []any
		outcome      guard.ApprovalOutcome
		savedPattern string
		steer        string
	}{
		{"esc denies", []any{esc}, guard.Deny, "", ""},
		{"key 3 denies", []any{"3"}, guard.Deny, "", ""},
		{"key 5 denies and goes on", []any{"5"}, guard.DenyContinue, "", ""},
		{"down, down, enter", []any{down, down, enter}, guard.Deny, "", ""},
		{"down stops at the last option", []any{down, down, down, down, down, down, enter}, guard.DenyContinue, "", ""},
		{"up stops at the first option", []any{up, down, enter}, guard.AllowAlways, "^ls", ""},
		{"enter on the steer option", []any{down, down, down, enter, "try another approach", enter},
			guard.DenySteer, "", "try another approach"},
		{"enter allows once", []any{enter}, guard.AllowOnce, "", ""},
		{"allow always keeps the default pattern", []any{"2"}, guard.AllowAlways, "^ls", ""},
		{"edited pattern is saved", []any{"e", " -- extra", enter, "2"},
			guard.AllowAlways, "^ls -- extra", ""},
		{"esc reverts the pattern edit", []any{"e", "DISCARDED", esc, "2"},
			guard.AllowAlways, "^ls", ""},
		{"deny and steer", []any{"4", "use rg instead", enter},
			guard.DenySteer, "", "use rg instead"},
		{"esc leaves steer mode without a decision", []any{"4", "cancel me", esc, "1"},
			guard.AllowOnce, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, ch := sendReq(newSized(), lsReq)
			requireView(t, m, "$ ls")
			for _, k := range c.keys {
				if s, ok := k.(string); ok {
					m = typeKeys(m, s)
				} else {
					m = apply(m, k.(tea.Msg))
				}
			}
			dec := requireDecision(t, ch)
			if dec.Outcome != c.outcome {
				t.Errorf("outcome = %q, want %q", dec.Outcome, c.outcome)
			}
			if dec.SavedPattern != c.savedPattern {
				t.Errorf("SavedPattern = %q, want %q", dec.SavedPattern, c.savedPattern)
			}
			if dec.SteerMessage != c.steer {
				t.Errorf("SteerMessage = %q, want %q", dec.SteerMessage, c.steer)
			}
			if dec.SudoPassword != "" {
				t.Errorf("SudoPassword = %q, want empty for a non-sudo prompt", dec.SudoPassword)
			}
		})
	}
}

func TestApprovalArrowDownChangesSelection(t *testing.T) {
	m, _ := sendReq(newSized(), lsReq)
	requireView(t, m, "› 1")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	requireView(t, m, "› 2")
}

func TestApprovalSteerEmptyMessageKeepsPrompt(t *testing.T) {
	m, ch := sendReq(newSized(), lsReq)
	m = apply(m, tuitest.Text("4"))
	m = typeKeys(m, "  ")
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireView(t, m, "Tell it what to do instead")
	select {
	case dec := <-ch:
		t.Fatalf("empty message sent the decision %+v", dec)
	default:
	}

	m = typeKeys(m, "use ls -l")
	apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if dec := requireDecision(t, ch); dec.Outcome != guard.DenySteer || dec.SteerMessage != "use ls -l" {
		t.Fatalf("decision = %+v, want DenySteer with the message", dec)
	}
}

func TestApprovalSummary_ExpandToggle(t *testing.T) {
	req := lsReq
	req.Input = json.RawMessage(fmt.Sprintf(`{"command":%q}`, strings.Repeat("y", 600)))
	m, _ := sendReq(newSized(), req)
	requireView(t, m, "v shows the full command")

	m = apply(m, tuitest.Text("v"))
	view := plainView(m)
	if strings.Contains(view, "v shows the full command") {
		t.Errorf("hint still shown after expanding:\n%s", view)
	}
	if !strings.Contains(view, strings.Repeat("y", 50)) {
		t.Errorf("full argument not shown after expanding:\n%s", view)
	}
}

func TestApprovalEditInvalidPatternKeepsEditing(t *testing.T) {
	for name, typed := range map[string]string{"empty": "", "invalid regex": "c++"} {
		t.Run(name, func(t *testing.T) {
			m, ch := sendReq(newSized(), lsReq)
			requireView(t, m, "$ ls")

			m = apply(m, tuitest.Text("e"))
			for range 3 {
				m = apply(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
			}
			m = typeKeys(m, typed)
			m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
			requireView(t, m, "Error:")

			select {
			case dec := <-ch:
				t.Fatalf("dialog should stay open, got decision %+v", dec)
			default:
			}
		})
	}
}

func typeKeys(m *tui.Model, s string) *tui.Model {
	for _, r := range s {
		m = apply(m, tuitest.Text(string(r)))
	}
	return m
}

func typeAndEnter(m *tui.Model, s string) *tui.Model {
	return apply(typeKeys(m, s), tea.KeyPressMsg{Code: tea.KeyEnter})
}

func requireView(t *testing.T, m *tui.Model, want string) {
	t.Helper()
	if view := plainView(m); !strings.Contains(view, want) {
		t.Fatalf("view lacks %q:\n%s", want, view)
	}
}
