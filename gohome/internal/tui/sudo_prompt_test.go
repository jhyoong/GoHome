package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

// sizedModel returns a new Model with a w x h window.
func sizedModel(w, h int) *Model {
	m := New(nil, "")
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

// sendReq sends req to m with a buffered reply channel and returns the channel.
func sendReq(m *Model, req guard.ApprovalRequest) chan guard.ApprovalDecision {
	ch := make(chan guard.ApprovalDecision, 1)
	m.Update(ApprovalReqMsg{Req: req, Reply: ch})
	return ch
}

// jsonInput builds a one-key JSON tool input.
func jsonInput(key, value string) json.RawMessage {
	input, _ := json.Marshal(map[string]string{key: value})
	return input
}

func sendSudoReq(m *Model, sessionID, command string) chan guard.ApprovalDecision {
	return sendReq(m, guard.ApprovalRequest{
		SessionID: sessionID, Tool: "shell", Input: jsonInput("command", command),
		SuggestedPattern: "^sudo", NeedsSudoPassword: true,
	})
}

func pressKey(m *Model, k tea.KeyPressMsg) { m.Update(k) }

func typeRunes(m *Model, s string) {
	for _, r := range s {
		m.Update(tuitest.Text(string(r)))
	}
}

func requireNoReply(t *testing.T, ch chan guard.ApprovalDecision) {
	t.Helper()
	select {
	case dec := <-ch:
		t.Fatalf("unexpected reply: %+v", dec)
	default:
	}
}

func requireReply(t *testing.T, ch chan guard.ApprovalDecision) guard.ApprovalDecision {
	t.Helper()
	select {
	case dec := <-ch:
		return dec
	default:
		t.Fatal("expected a reply, got none")
		return guard.ApprovalDecision{}
	}
}

func TestSudo_AllowOpensPasswordStage(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo apt install vim")

	typeRunes(m, "1")

	requireNoReply(t, ch)
	if m.activeApproval == nil || !m.activeApproval.sudoStage {
		t.Fatal("expected password stage after Allow once")
	}
}

func TestSudo_PasswordStageAcceptsAllKeys(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo apt install vim")
	typeRunes(m, "1")

	typeRunes(m, "1v4e")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	typeRunes(m, "23")
	requireNoReply(t, ch)

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	dec := requireReply(t, ch)
	if dec.Outcome != guard.AllowOnce {
		t.Errorf("outcome: got %q, want AllowOnce", dec.Outcome)
	}
	if dec.SudoPassword != "1v4e23" {
		t.Errorf("password: got %q, want %q", dec.SudoPassword, "1v4e23")
	}
}

func TestSudo_PasswordStagePaste(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")

	m.Update(tea.PasteMsg{Content: "pa55word"})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if dec := requireReply(t, ch); dec.SudoPassword != "pa55word" {
		t.Errorf("password: got %q, want pa55word", dec.SudoPassword)
	}
}

func TestSudo_EscReturnsToMenu(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")
	typeRunes(m, "abc")

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})

	requireNoReply(t, ch)
	if m.activeApproval == nil || m.activeApproval.sudoStage {
		t.Fatal("expected to be back on the approval menu")
	}
	if v := m.activeApproval.passwordInput.Value(); v != "" {
		t.Errorf("password should be cleared on Esc, got %q", v)
	}

	// From the menu, 3 denies.
	typeRunes(m, "3")
	if dec := requireReply(t, ch); dec.Outcome != guard.Deny {
		t.Errorf("outcome: got %q, want Deny", dec.Outcome)
	}
}

func TestSudo_CtrlCDeniesInPasswordStage(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")
	typeRunes(m, "secret")

	pressKey(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	dec := requireReply(t, ch)
	if dec.Outcome != guard.Deny {
		t.Errorf("outcome: got %q, want Deny", dec.Outcome)
	}
	if dec.SudoPassword != "" {
		t.Errorf("password must not be sent on deny, got %q", dec.SudoPassword)
	}
}

func TestSudo_EmptyPasswordShowsError(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	requireNoReply(t, ch)
	if m.activeApproval.sudoErr != "Password required" {
		t.Errorf("sudoErr: got %q", m.activeApproval.sudoErr)
	}
	typeRunes(m, "x")
	if m.activeApproval.sudoErr != "" {
		t.Errorf("sudoErr should clear on typing, got %q", m.activeApproval.sudoErr)
	}
}

func TestSudo_AllowAlwaysKeepsPattern(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "2")
	typeRunes(m, "pw")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	dec := requireReply(t, ch)
	if dec.Outcome != guard.AllowAlways {
		t.Errorf("outcome: got %q, want AllowAlways", dec.Outcome)
	}
	if dec.SavedPattern != "^sudo" {
		t.Errorf("pattern: got %q, want ^sudo", dec.SavedPattern)
	}
	if dec.SudoPassword != "pw" {
		t.Errorf("password: got %q, want pw", dec.SudoPassword)
	}
}

func TestSudo_ArrowEnterOpensPasswordStage(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendSudoReq(m, "main", "sudo true")

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // default selection is Allow once

	requireNoReply(t, ch)
	if !m.activeApproval.sudoStage {
		t.Fatal("expected password stage after Enter on Allow once")
	}
}

func TestSudo_PgUpInPasswordStageDoesNotTouchField(t *testing.T) {
	m := sizedModel(80, 24)
	sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")
	typeRunes(m, "ab")

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgDown})

	if v := m.activeApproval.passwordInput.Value(); v != "ab" {
		t.Errorf("password: got %q, want ab", v)
	}
}

func TestSudo_DialogRender(t *testing.T) {
	m := sizedModel(80, 24)
	sendSudoReq(m, "main", "sudo apt install vim")

	menu := StripAnsi(m.View().Content)
	if strings.Contains(menu, "Password:") {
		t.Error("menu stage should not show the password field")
	}

	typeRunes(m, "1")
	typeRunes(m, "abc")
	view := StripAnsi(m.View().Content)
	for _, want := range []string{
		"SUDO PASSWORD REQUIRED",
		"sudo apt install vim",
		"Password: ***",
		"Enter: run | Esc: back | Ctrl+C: deny",
		"sudo password needed",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "abc") {
		t.Error("password text must not be rendered")
	}
}

func TestSudo_DialogShowsSubagentLabel(t *testing.T) {
	m := sizedModel(80, 24)
	sendSudoReq(m, "sub-1", "sudo true")
	typeRunes(m, "1")

	if view := StripAnsi(m.View().Content); !strings.Contains(view, "[sub-1] SUDO PASSWORD REQUIRED") {
		t.Errorf("missing subagent label:\n%s", view)
	}
}

func TestSudo_DialogShowsError(t *testing.T) {
	m := sizedModel(80, 24)
	sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if view := StripAnsi(m.View().Content); !strings.Contains(view, "Password required") {
		t.Errorf("missing error line:\n%s", view)
	}
}

// dialogHeight returns the number of lines between the sudo dialog's top and
// bottom borders (inclusive).
func dialogHeight(t *testing.T, view string) int {
	t.Helper()
	lines := strings.Split(view, "\n")
	top, bottom := -1, -1
	for i, l := range lines {
		if strings.HasPrefix(l, "╔") {
			top = i
		}
		if strings.HasPrefix(l, "╚") {
			bottom = i
		}
	}
	if top < 0 || bottom < 0 {
		t.Fatalf("dialog borders not found:\n%s", view)
	}
	return bottom - top + 1
}

func requireMaxWidth(t *testing.T, view string, maxW int) {
	t.Helper()
	for i, l := range strings.Split(view, "\n") {
		if w := VisualWidth(l); w > maxW {
			t.Errorf("line %d is %d wide (max %d): %q", i, w, maxW, l)
		}
	}
}

func TestSudo_LongCommandWrapsToContentWidth(t *testing.T) {
	short := "sudo true"
	// Both are longer than 3*74 columns; one with spaces, one without.
	longWords := "sudo echo " + strings.Repeat("abcdefghi ", 40)
	longSolid := "sudo " + strings.Repeat("x", 400)

	m := sizedModel(80, 24)
	sendSudoReq(m, "main", short)
	typeRunes(m, "1")
	// Short command: header + 1 cmd line + blank + password + err + hint + 2 borders.
	if h := dialogHeight(t, StripAnsi(m.View().Content)); h != 8 {
		t.Fatalf("short command dialog height = %d, want 8", h)
	}

	for _, cmd := range []string{longWords, longSolid} {
		m := sizedModel(80, 24)
		sendSudoReq(m, "main", cmd)

		menu := StripAnsi(m.View().Content)
		requireMaxWidth(t, menu, 80)
		if !strings.Contains(menu, "(v to expand)") {
			t.Errorf("menu stage should be truncated:\n%s", menu)
		}

		typeRunes(m, "1")
		view := StripAnsi(m.View().Content)
		requireMaxWidth(t, view, 80)
		// Command capped at 3 lines: 2 more than the short command.
		if h := dialogHeight(t, view); h != 10 {
			t.Errorf("long command dialog height = %d, want 10:\n%s", h, view)
		}
		if !strings.Contains(view, " ...") {
			t.Errorf("truncated command should end with ...:\n%s", view)
		}
	}
}

func TestSudo_LongPasswordStaysOnOneLine(t *testing.T) {
	m := sizedModel(80, 24)
	sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")
	before := dialogHeight(t, StripAnsi(m.View().Content))
	typeRunes(m, strings.Repeat("p", 200))
	view := StripAnsi(m.View().Content)
	requireMaxWidth(t, view, 80)
	if h := dialogHeight(t, view); h != before {
		t.Errorf("dialog height changed from %d to %d with a long password", before, h)
	}
}

func enterSudoPassword(t *testing.T, m *Model, command, password string) guard.ApprovalDecision {
	t.Helper()
	ch := sendSudoReq(m, "main", command)
	typeRunes(m, "1")
	typeRunes(m, password)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	return requireReply(t, ch)
}

func lastNotice(m *Model) string {
	tl := m.sessions[m.focused].Timeline
	for i := len(tl) - 1; i >= 0; i-- {
		if tl[i].Kind == KindNotice {
			return tl[i].Text
		}
	}
	return ""
}

// sendToolRoundtrip sends a tool call event followed by its result on the
// given session.
func sendToolRoundtrip(m *Model, sessionID, tool, callID, result string) {
	m.Update(AgentEventMsg{SessionID: sessionID, Ev: agent.Event{
		Kind:       agent.EventToolCallDone,
		SessionID:  sessionID,
		ToolName:   tool,
		ToolCallID: callID,
		InputJSON:  `{}`,
	}})
	m.Update(AgentEventMsg{SessionID: sessionID, Ev: agent.Event{
		Kind:      agent.EventToolResult,
		SessionID: sessionID,
		Result:    &agent.ToolResult{ToolUseID: callID, Content: result, IsError: true},
	}})
}

func TestSudo_CacheOffAlwaysAsks(t *testing.T) {
	m := sizedModel(80, 24)
	enterSudoPassword(t, m, "sudo true", "pw")

	ch := sendSudoReq(m, "main", "sudo ls")
	typeRunes(m, "1")
	requireNoReply(t, ch)
	if !m.activeApproval.sudoStage {
		t.Fatal("cache off: expected password stage on second sudo")
	}
	if m.sudoPasswordCache != "" {
		t.Error("cache off: password must not be stored")
	}
}

func TestSudo_CacheOnSkipsDialog(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})
	enterSudoPassword(t, m, "sudo true", "pw")

	ch := sendSudoReq(m, "main", "sudo ls")
	typeRunes(m, "1")

	dec := requireReply(t, ch)
	if dec.Outcome != guard.AllowOnce || dec.SudoPassword != "pw" {
		t.Errorf("got %+v, want AllowOnce with cached pw", dec)
	}
	if got := lastNotice(m); got != "Using cached sudo password" {
		t.Errorf("notice: got %q", got)
	}
	if m.activeApproval != nil {
		t.Error("approval should be resolved without a dialog")
	}
}

func TestSudo_CacheOnAllowAlways(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})
	enterSudoPassword(t, m, "sudo true", "pw")

	ch := sendSudoReq(m, "main", "sudo ls")
	typeRunes(m, "2")

	dec := requireReply(t, ch)
	if dec.Outcome != guard.AllowAlways {
		t.Errorf("outcome: got %q, want AllowAlways", dec.Outcome)
	}
	if dec.SavedPattern != "^sudo" {
		t.Errorf("pattern: got %q, want ^sudo", dec.SavedPattern)
	}
	if dec.SudoPassword != "pw" {
		t.Errorf("password: got %q, want pw", dec.SudoPassword)
	}
	if m.activeApproval != nil {
		t.Error("approval should be resolved without a dialog")
	}
}

func TestSudo_SubagentRejectionClearsCache(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})
	enterSudoPassword(t, m, "sudo true", "pw")
	m.Update(AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionStarted,
		SessionID: "sub-1",
	}})

	sendToolRoundtrip(m, "sub-1", "shell", "call-1", "Password:Sorry, try again.\n")

	if m.sudoPasswordCache != "" {
		t.Error("cache should be cleared after a subagent rejection")
	}
	found := false
	for _, e := range m.sessions["sub-1"].Timeline {
		if e.Kind == KindNotice && e.Text == "Cached sudo password was rejected and cleared" {
			found = true
		}
	}
	if !found {
		t.Error("rejection notice missing from sub-1 timeline")
	}
}

func TestSudo_RejectedPasswordClearsCache(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})
	enterSudoPassword(t, m, "sudo true", "wrong")

	sendToolRoundtrip(m, "main", "shell", "call-1", "Password:Sorry, try again.\nsudo: no password was provided\n")

	if m.sudoPasswordCache != "" {
		t.Error("cache should be cleared after rejection")
	}
	if got := lastNotice(m); got != "Cached sudo password was rejected and cleared" {
		t.Errorf("notice: got %q", got)
	}

	ch := sendSudoReq(m, "main", "sudo ls")
	typeRunes(m, "1")
	requireNoReply(t, ch)
	if !m.activeApproval.sudoStage {
		t.Fatal("expected password stage after cache was cleared")
	}
}

func TestSudo_NonShellResultKeepsCache(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})
	enterSudoPassword(t, m, "sudo true", "pw")

	sendToolRoundtrip(m, "main", "read", "call-1", "notes.txt: Sorry, try again.")

	if m.sudoPasswordCache != "pw" {
		t.Errorf("cache should be kept for non-shell results, got %q", m.sudoPasswordCache)
	}
	if got := lastNotice(m); got == "Cached sudo password was rejected and cleared" {
		t.Error("unexpected rejection notice for non-shell result")
	}
}

func TestSudoRejected(t *testing.T) {
	cases := map[string]bool{
		"Sorry, try again.":                   true,
		"sudo: 3 incorrect password attempts": true,
		"sudo: 1 incorrect password attempt":  true,
		// Shell tool output after a failed sudo -v pre-auth step.
		"exit 1\nSorry, try again.\nsudo: no password was provided\nsudo: 1 incorrect password attempt\ngohome: sudo pre-authentication failed, command not run\n": true,
		// Any pre-auth failure carries the marker, so it counts as rejected.
		"exit 1\nsudo: not found\ngohome: sudo pre-authentication failed, command not run\n": true,
		// Locale-independent: only the gohome marker is present.
		"exit 1\nTut mir leid, versuchen Sie es erneut.\n" + tools.SudoPreauthFailedMarker + "\n": true,
		"Reading package lists... Done": false,
		"":                              false,
	}
	for in, want := range cases {
		if got := sudoRejected(in); got != want {
			t.Errorf("sudoRejected(%q) = %v, want %v", in, got, want)
		}
	}
}

// A queued sudo approval must start fresh after the first is resolved.
func TestSudo_QueuedApprovalStartsFresh(t *testing.T) {
	m := sizedModel(80, 24)
	ch1 := sendSudoReq(m, "main", "sudo true")
	ch2 := sendSudoReq(m, "main", "sudo ls")

	typeRunes(m, "1")
	typeRunes(m, "pw")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireReply(t, ch1)

	requireNoReply(t, ch2)
	ap := m.activeApproval
	if ap == nil {
		t.Fatal("expected queued approval to become active")
	}
	if ap.sudoStage || ap.passwordInput.Value() != "" || ap.sudoErr != "" {
		t.Errorf("queued approval not fresh: stage=%v value=%q err=%q",
			ap.sudoStage, ap.passwordInput.Value(), ap.sudoErr)
	}
}

func TestViewFitsWindowWithApprovals(t *testing.T) {
	cases := []struct {
		name    string
		command string
	}{
		{"short command", "sudo apt install vim"},
		{"long command", "sudo apt install " + strings.Repeat("package-name ", 20)},
	}
	for _, withStrip := range []bool{true, false} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%s/strip=%v", tc.name, withStrip), func(t *testing.T) {
				m := sizedModel(80, 24)
				if withStrip {
					// A running subagent makes the strip visible.
					m.getOrCreateSession("c1", 1).InFlight = true
				}
				// Fill the timeline so the chat wants all available height.
				for i := 0; i < 50; i++ {
					m.AddTimelineEntry("main", TimelineEntry{Kind: KindNotice, Text: "line"})
				}

				check := func(stage string) {
					t.Helper()
					view := m.View().Content
					lines := strings.Count(view, "\n") + 1
					if lines > 24 {
						t.Errorf("%s: view has %d lines, window is 24", stage, lines)
					}
					if hasStrip := strings.HasPrefix(StripAnsi(view), "Session:"); hasStrip != withStrip {
						t.Errorf("%s: session strip presence is wrong", stage)
					}
				}

				sendSudoReq(m, "main", tc.command)
				check("approval menu")
				typeRunes(m, "v")
				check("expanded menu")
				typeRunes(m, "1")
				check("password dialog")
			})
		}
	}
}

// sendPasswordOnlyReq sends a request for a whitelisted sudo command, which
// only needs the password.
func sendPasswordOnlyReq(m *Model, sessionID, command string) chan guard.ApprovalDecision {
	return sendReq(m, guard.ApprovalRequest{
		SessionID: sessionID, Tool: "shell", Input: jsonInput("command", command),
		Summary: command, NeedsSudoPassword: true, PasswordOnly: true,
	})
}

func TestSudoPasswordOnly_OpensDialogAtOnce(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendPasswordOnlyReq(m, "main", "sudo apt update")

	requireNoReply(t, ch)
	if m.activeApproval == nil || !m.activeApproval.sudoStage {
		t.Fatal("expected password stage right away")
	}
}

func TestSudoPasswordOnly_EnterReplies(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendPasswordOnlyReq(m, "main", "sudo apt update")

	typeRunes(m, "secret")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	dec := requireReply(t, ch)
	if dec.Outcome != guard.AllowOnce || dec.SudoPassword != "secret" {
		t.Errorf("got %+v, want AllowOnce with secret", dec)
	}
	if m.activeApproval != nil {
		t.Error("approval should be resolved")
	}
}

func TestSudoPasswordOnly_EscDenies(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendPasswordOnlyReq(m, "main", "sudo apt update")
	typeRunes(m, "abc")

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})

	dec := requireReply(t, ch)
	if dec.Outcome != guard.Deny {
		t.Errorf("outcome: got %q, want Deny", dec.Outcome)
	}
	if dec.SudoPassword != "" {
		t.Error("deny must not carry a password")
	}
	if m.activeApproval != nil {
		t.Error("approval should be resolved")
	}
}

func TestSudoPasswordOnly_CacheOnUsesCache(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})
	m.sudoPasswordCache = "pw"

	ch := sendPasswordOnlyReq(m, "main", "sudo apt update")

	dec := requireReply(t, ch)
	if dec.Outcome != guard.AllowOnce || dec.SudoPassword != "pw" {
		t.Errorf("got %+v, want AllowOnce with cached pw", dec)
	}
	if m.activeApproval != nil {
		t.Error("no prompt should be created when the cache is used")
	}
	if got := lastNotice(m); got != "Using cached sudo password" {
		t.Errorf("notice: got %q", got)
	}
}

func TestSudoPasswordOnly_CacheOnEmptyAsksAndCaches(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})

	ch := sendPasswordOnlyReq(m, "main", "sudo apt update")
	requireNoReply(t, ch)
	if m.activeApproval == nil || !m.activeApproval.sudoStage {
		t.Fatal("expected password stage when the cache is empty")
	}

	typeRunes(m, "pw")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireReply(t, ch)
	if m.sudoPasswordCache != "pw" {
		t.Errorf("cache: got %q, want pw", m.sudoPasswordCache)
	}
}

func TestSudoPasswordOnly_DialogHint(t *testing.T) {
	m := sizedModel(80, 24)
	sendPasswordOnlyReq(m, "main", "sudo apt update")
	view := StripAnsi(m.View().Content)
	if !strings.Contains(view, "Enter: run | Esc: deny") {
		t.Errorf("password-only hint missing:\n%s", view)
	}
	if strings.Contains(view, "Esc: back") {
		t.Errorf("password-only dialog must not offer Esc: back:\n%s", view)
	}

	m2 := sizedModel(80, 24)
	sendSudoReq(m2, "main", "sudo apt update")
	typeRunes(m2, "1")
	if view := StripAnsi(m2.View().Content); !strings.Contains(view, "Enter: run | Esc: back | Ctrl+C: deny") {
		t.Errorf("normal hint missing:\n%s", view)
	}
}

func TestSudoPasswordOnly_QueuedOpensInPasswordStage(t *testing.T) {
	m := sizedModel(80, 24)
	ch1 := sendSudoReq(m, "main", "sudo true")
	ch2 := sendPasswordOnlyReq(m, "main", "sudo ls")

	typeRunes(m, "3")
	requireReply(t, ch1)

	requireNoReply(t, ch2)
	ap := m.activeApproval
	if ap == nil || !ap.sudoStage {
		t.Fatal("expected queued password-only request in password stage")
	}
	typeRunes(m, "pw")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if dec := requireReply(t, ch2); dec.Outcome != guard.AllowOnce || dec.SudoPassword != "pw" {
		t.Errorf("got %+v, want AllowOnce with pw", dec)
	}
}

func TestSudoPasswordOnly_QueuedUsesCacheFilledWhileWaiting(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSettings(config.Settings{CacheSudoPassword: true})
	chA := sendSudoReq(m, "main", "sudo true")
	chB := sendPasswordOnlyReq(m, "main", "sudo ls")
	requireNoReply(t, chB)

	typeRunes(m, "1")
	typeRunes(m, "pw")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	requireReply(t, chA)

	dec := requireReply(t, chB)
	if dec.Outcome != guard.AllowOnce || dec.SudoPassword != "pw" {
		t.Errorf("got %+v, want AllowOnce with cached pw", dec)
	}
	if m.activeApproval != nil {
		t.Error("no prompt should stay active")
	}
	if got := lastNotice(m); got != "Using cached sudo password" {
		t.Errorf("notice: got %q", got)
	}
}

func TestSudoPasswordOnly_TabExpandsFullCommand(t *testing.T) {
	m := sizedModel(80, 24)
	cmd := "git status;\nsudo chown nobody /etc/passwd\necho one\necho two\necho three"
	sendPasswordOnlyReq(m, "main", cmd)

	collapsed := renderSudoDialog(m.activeApproval, 80, 0, "main")
	if strings.Contains(collapsed, "echo three") {
		t.Fatal("collapsed dialog should cap the command")
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
	expanded := renderSudoDialog(m.activeApproval, 80, 0, "main")
	if !strings.Contains(expanded, "echo three") {
		t.Errorf("expanded dialog should show every line:\n%s", expanded)
	}
	if m.activeApproval.passwordInput.Value() != "" {
		t.Error("expand key must not type into the password field")
	}
}
