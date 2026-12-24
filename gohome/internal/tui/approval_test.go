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

// lsReq is a shell approval request for "ls" with the pattern "^ls".
var lsReq = guard.ApprovalRequest{
	SessionID: "main", Tool: "shell", Input: json.RawMessage(`{"command":"ls"}`), SuggestedPattern: "^ls",
}

// requireDecision returns the decision waiting on ch, and fails when there is
// none. The model answers inside Update, so the reply is already there.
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

// The one approval test that runs a real program: the overlay is drawn, and a
// key press reaches the reply channel.
func TestApprovalOverlayShowsAndAllowOnce(t *testing.T) {
	tm := teatest.NewTestModel(t, tui.New(nil, ""), teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() { _ = tm.Quit() })

	ch := make(chan guard.ApprovalDecision, 1)
	tm.Send(tui.ApprovalReqMsg{Req: lsReq, Reply: ch})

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

// Each row sends keys to an open approval prompt for "ls" and checks the
// decision. No row is a sudo prompt, so no decision may carry a password.
func TestApprovalKeys(t *testing.T) {
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	esc := tea.KeyPressMsg{Code: tea.KeyEsc}
	for _, c := range []struct {
		name         string
		keys         []any
		outcome      guard.ApprovalOutcome
		savedPattern string
		steer        string
	}{
		{"esc denies", []any{esc}, guard.Deny, "", ""},
		{"key 3 denies", []any{"3"}, guard.Deny, "", ""},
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

func TestApprovalArrowDownDownEnterDenies(t *testing.T) {
	m, ch := sendReq(newSized(), lsReq)
	requireView(t, m, "› 1")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	requireView(t, m, "› 3")

	apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if dec := requireDecision(t, ch); dec.Outcome != guard.Deny {
		t.Fatalf("expected Deny, got %q", dec.Outcome)
	}
}

func TestApprovalArrowUpClampsAtZero(t *testing.T) {
	m, _ := sendReq(newSized(), lsReq)
	requireView(t, m, "› 1")

	// Press Up while already at option 0; selection should stay at 0.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyUp})
	requireView(t, m, "› 1")

	// One Down then reaches option 1, which proves we started from 0, not -1.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	requireView(t, m, "› 2")
}

func TestApprovalArrowDownEnterAllowAlways(t *testing.T) {
	m, ch := sendReq(newSized(), lsReq)
	requireView(t, m, "› 1")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	requireView(t, m, "› 2")

	apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	dec := requireDecision(t, ch)
	if dec.Outcome != guard.AllowAlways {
		t.Fatalf("expected AllowAlways, got %q", dec.Outcome)
	}
	if dec.SavedPattern != "^ls" {
		t.Fatalf("expected SavedPattern %q, got %q", "^ls", dec.SavedPattern)
	}
}

func TestApprovalArrowToSteerEntersSteerMode(t *testing.T) {
	m, ch := sendReq(newSized(), lsReq)
	requireView(t, m, "› 1")

	// Press Down 3 times to reach option 3 (Deny+steer).
	for range 3 {
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	requireView(t, m, "› 4")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireView(t, m, "Tell it what to do instead")

	m = typeKeys(m, "try another approach")
	apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	dec := requireDecision(t, ch)
	if dec.Outcome != guard.DenySteer {
		t.Fatalf("expected DenySteer, got %q", dec.Outcome)
	}
	if dec.SteerMessage != "try another approach" {
		t.Fatalf("expected SteerMessage %q, got %q", "try another approach", dec.SteerMessage)
	}
}

// A long command is cut with a "v shows the full command" hint; v shows all of it.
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

			// Clear the pattern box, type the bad value, and confirm.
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

// typeKeys sends each rune of s as a key press.
func typeKeys(m *tui.Model, s string) *tui.Model {
	for _, r := range s {
		m = apply(m, tuitest.Text(string(r)))
	}
	return m
}

// typeAndEnter types s and presses Enter.
func typeAndEnter(m *tui.Model, s string) *tui.Model {
	return apply(typeKeys(m, s), tea.KeyPressMsg{Code: tea.KeyEnter})
}

// requireView fails when the rendered view, as plain text, lacks want.
func requireView(t *testing.T, m *tui.Model, want string) {
	t.Helper()
	if view := plainView(m); !strings.Contains(view, want) {
		t.Fatalf("view lacks %q:\n%s", want, view)
	}
}
