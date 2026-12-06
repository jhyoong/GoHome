package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

// sendShellReq sends a shell approval request with the given suggested
// pattern and sudo flag.
func sendShellReq(m *Model, command, pattern string, sudo bool) chan guard.ApprovalDecision {
	ch := make(chan guard.ApprovalDecision, 1)
	input, _ := json.Marshal(map[string]string{"command": command})
	m.Update(ApprovalReqMsg{
		Req: guard.ApprovalRequest{
			SessionID:         "main",
			Tool:              "shell",
			Input:             input,
			SuggestedPattern:  pattern,
			NeedsSudoPassword: sudo,
		},
		Reply: ch,
	})
	return ch
}

func renderActiveApproval(m *Model) string {
	return renderApprovalOverlay(m.activeApproval, 80, 0, "main")
}

// With no suggested pattern, the user can still write one, so the edit hint
// is shown.
func TestApproval_EmptyPatternShowsEditHint(t *testing.T) {
	m := newSudoTestModel()
	sendShellReq(m, "git status; echo x", "", false)

	out := renderActiveApproval(m)
	if !strings.Contains(out, "[2] Allow always  (e edit)") {
		t.Errorf("edit hint missing:\n%s", out)
	}
}

// The pattern error from a failed Allow always is cleared when the user
// moves to another option.
func TestApproval_ArrowClearsPatternError(t *testing.T) {
	m := newSudoTestModel()
	ch := sendShellReq(m, "git status; echo x", "", false)

	typeRunes(m, "2")
	requireNoReply(t, ch)
	if m.activeApproval.patternErr == "" {
		t.Fatal("expected a pattern error after Allow always with no pattern")
	}

	pressKey(m, tea.KeyDown)
	if m.activeApproval.patternErr != "" {
		t.Errorf("patternErr after Down: got %q, want empty", m.activeApproval.patternErr)
	}
	typeRunes(m, "2")
	pressKey(m, tea.KeyUp)
	if m.activeApproval.patternErr != "" {
		t.Errorf("patternErr after Up: got %q, want empty", m.activeApproval.patternErr)
	}
}

// A sudo command with no suggested pattern cannot be edited, so Allow always
// is marked as not available.
func TestApproval_SudoEmptyPatternNotAvailable(t *testing.T) {
	m := newSudoTestModel()
	ch := sendShellReq(m, "sudo ls; id", "", true)

	out := renderActiveApproval(m)
	if !strings.Contains(out, "[2] Allow always  (not available for this command)") {
		t.Errorf("not-available label missing:\n%s", out)
	}
	if strings.Contains(out, "(e edit)") {
		t.Errorf("sudo prompt should not offer editing:\n%s", out)
	}

	typeRunes(m, "2")
	requireNoReply(t, ch)
	if m.activeApproval.sudoStage {
		t.Error("Allow always opened the password stage")
	}
	const want = "Allow always is not available for this command"
	if m.activeApproval.patternErr != want {
		t.Errorf("patternErr: got %q, want %q", m.activeApproval.patternErr, want)
	}
}

// Editing is disabled for sudo, so a sudo prompt with a pattern shows the
// pattern without the edit hint.
func TestApproval_SudoPatternHasNoEditHint(t *testing.T) {
	m := newSudoTestModel()
	sendShellReq(m, "sudo true", `^sudo true$`, true)

	out := renderActiveApproval(m)
	if !strings.Contains(out, "[2] Allow always  ^sudo true$") {
		t.Errorf("pattern missing:\n%s", out)
	}
	if strings.Contains(out, "(e edit)") {
		t.Errorf("sudo prompt should not offer editing:\n%s", out)
	}
}

// Only shell and web_fetch have a pattern to edit: other tools hide the edit
// hint, say what Allow always does, and ignore the e key.
func TestApproval_NonShellHasNoPatternEdit(t *testing.T) {
	m := newSudoTestModel()
	input, _ := json.Marshal(map[string]string{"query": "golang"})
	m.Update(ApprovalReqMsg{
		Req:   guard.ApprovalRequest{SessionID: "main", Tool: "web_search", Input: input},
		Reply: make(chan guard.ApprovalDecision, 1),
	})

	out := renderActiveApproval(m)
	if strings.Contains(out, "e edit") {
		t.Errorf("edit hint shown for non-shell tool:\n%s", out)
	}
	if !strings.Contains(out, "[2] Allow always  (every web_search call)") {
		t.Errorf("allow always label missing:\n%s", out)
	}

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if m.activeApproval == nil || m.activeApproval.editing {
		t.Errorf("e opened the pattern editor on a non-shell prompt")
	}
}

// sendFetchReq sends a web_fetch approval request with the given suggested
// host.
func sendFetchReq(m *Model, url, host string) chan guard.ApprovalDecision {
	ch := make(chan guard.ApprovalDecision, 1)
	input, _ := json.Marshal(map[string]string{"url": url})
	m.Update(ApprovalReqMsg{
		Req:   guard.ApprovalRequest{SessionID: "main", Tool: "web_fetch", Input: input, SuggestedPattern: host},
		Reply: ch,
	})
	return ch
}

// web_fetch shows the suggested host, and Allow always saves it.
func TestApproval_WebFetchSavesHost(t *testing.T) {
	m := newSudoTestModel()
	ch := sendFetchReq(m, "https://docs.python.org/3/", "docs.python.org")

	out := renderActiveApproval(m)
	if !strings.Contains(out, "[2] Allow always  docs.python.org  (e edit)") {
		t.Errorf("host not shown:\n%s", out)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	dec := <-ch
	if dec.Outcome != guard.AllowAlways || dec.SavedPattern != "docs.python.org" {
		t.Errorf("decision = %+v, want AllowAlways with docs.python.org", dec)
	}
}

// The host can be edited to a wildcard; an invalid host keeps the editor open.
func TestApproval_WebFetchEditHost(t *testing.T) {
	m := newSudoTestModel()
	ch := sendFetchReq(m, "https://api.github.com/x", "api.github.com")

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if !m.activeApproval.editing {
		t.Fatal("e did not open the host editor")
	}
	m.activeApproval.patternInput.SetValue("https://github.com/x")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.activeApproval.editing || m.activeApproval.patternErr == "" {
		t.Fatalf("invalid host accepted: editing=%v err=%q", m.activeApproval.editing, m.activeApproval.patternErr)
	}
	m.activeApproval.patternInput.SetValue("*.GitHub.com")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.activeApproval.editing {
		t.Fatalf("valid host rejected: %q", m.activeApproval.patternErr)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	if dec := <-ch; dec.SavedPattern != "*.github.com" {
		t.Errorf("SavedPattern = %q, want *.github.com", dec.SavedPattern)
	}
}

// An empty host means every web_fetch call, and the label says so.
func TestApproval_WebFetchEmptyHostAllowsTool(t *testing.T) {
	m := newSudoTestModel()
	ch := sendFetchReq(m, "https://example.com/", "example.com")

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m.activeApproval.patternInput.SetValue("")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if out := renderActiveApproval(m); !strings.Contains(out, "[2] Allow always  (every web_fetch call)  (e edit)") {
		t.Errorf("empty host label missing:\n%s", out)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	if dec := <-ch; dec.Outcome != guard.AllowAlways || dec.SavedPattern != "" {
		t.Errorf("decision = %+v, want AllowAlways with no host", dec)
	}
}
