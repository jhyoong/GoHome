package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var ctrlZ = tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl}

// bgCall records a call of the Background callback.
type bgCall struct {
	policy BackgroundPolicy
	queued []agent.UserInput
}

// menuModel returns a model with a run going and a Background callback that
// records its calls and returns msg, err.
func menuModel(t *testing.T, msg string, err error) (*Model, *[]bgCall) {
	t.Helper()
	m := New(NewFrontend(), "")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	calls := &[]bgCall{}
	m.SetSlashCallbacks(SlashCallbacks{Background: func(p BackgroundPolicy, q []agent.UserInput) (string, error) {
		*calls = append(*calls, bgCall{p, q})
		return msg, err
	}})
	typeRunes(m, "start")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.runActive() {
		t.Fatal("no run active")
	}
	return m, calls
}

// update sends msg to m and returns the command.
func update(m *Model, msg tea.Msg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

// runCmd runs cmd, and the commands of a batch, each in its own goroutine.
func runCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		if b, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range b {
				runCmd(c)
			}
		}
	}()
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func menuOpen(m *Model) bool {
	_, ok := m.activeModal.(*BackgroundMenu)
	return ok
}

func TestBackgroundMenu_CtrlZIdleShowsStatus(t *testing.T) {
	m := New(nil, "")
	m.SetSlashCallbacks(SlashCallbacks{Background: func(BackgroundPolicy, []agent.UserInput) (string, error) {
		t.Fatal("callback called")
		return "", nil
	}})
	m.Update(ctrlZ)
	if menuOpen(m) || m.statusMsg != nothingRunningMsg {
		t.Errorf("open=%v status=%q", menuOpen(m), m.statusMsg)
	}
	if !strings.Contains(nothingRunningMsg, "gohome --resume") {
		t.Error("status text changed")
	}
}

func TestBackgroundMenu_NotConfigured(t *testing.T) {
	m := New(nil, "")
	m.handleSlashCommand("/background")
	if m.statusMsg != "/background: not configured" {
		t.Errorf("status = %q", m.statusMsg)
	}
}

func TestBackgroundMenu_SlashOpensMenu(t *testing.T) {
	m, _ := menuModel(t, "", nil)
	m.handleSlashCommand("/background")
	if !menuOpen(m) {
		t.Fatal("menu not open")
	}
	out := StripAnsi(m.View().Content)
	if !strings.Contains(out, "gohome keeps running here. The shell prompt does not come back.") {
		t.Errorf("view lacks the terminal note:\n%s", out)
	}
}

func TestBackgroundMenu_ChoicesCallCallback(t *testing.T) {
	for key, want := range map[string]BackgroundPolicy{"1": BackgroundPark, "3": BackgroundAuto, "4": BackgroundYolo, "2": BackgroundDeny} {
		m, calls := menuModel(t, "bye", nil)
		m.Update(ctrlZ)
		cmd := update(m, tuitest.Text(key))
		if len(*calls) != 1 || (*calls)[0].policy != want {
			t.Errorf("key %s: calls = %v, want %s", key, *calls, want)
		}
		if !isQuit(cmd) || m.DetachMessage() != "bye" {
			t.Errorf("key %s: quit=%v msg=%q", key, isQuit(cmd), m.DetachMessage())
		}
	}
}

func TestBackgroundMenu_EnterAndArrows(t *testing.T) {
	m, calls := menuModel(t, "", nil)
	m.Update(ctrlZ)
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(*calls) != 1 || (*calls)[0].policy != BackgroundAuto {
		t.Errorf("calls = %v", *calls)
	}
}

func TestBackgroundMenu_DenyGreyedWhenYoloOrAuto(t *testing.T) {
	for _, set := range []func(*Model){func(m *Model) { m.SetYolo(true) }, func(m *Model) { m.SetAuto(true) }} {
		m, calls := menuModel(t, "", nil)
		set(m)
		m.Update(ctrlZ)
		m.Update(tuitest.Text("2"))
		if len(*calls) != 0 || !menuOpen(m) {
			t.Fatalf("key 2 chose the deny row: calls=%v", *calls)
		}
		// Down skips row 2.
		m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		if got := m.activeModal.(*BackgroundMenu).selected; got != 2 {
			t.Errorf("selected = %d, want 2", got)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		if got := m.activeModal.(*BackgroundMenu).selected; got != 0 {
			t.Errorf("selected = %d, want 0", got)
		}
	}
}

func TestBackgroundMenu_EscAndFiveClose(t *testing.T) {
	for _, key := range []tea.Msg{tea.KeyPressMsg{Code: tea.KeyEscape}, tuitest.Text("5")} {
		m, calls := menuModel(t, "", nil)
		m.Update(ctrlZ)
		m.Update(key)
		if menuOpen(m) || len(*calls) != 0 {
			t.Errorf("open=%v calls=%v", menuOpen(m), *calls)
		}
	}
}

func TestBackgroundMenu_EscDoesNotCountTowardsCancel(t *testing.T) {
	m, _ := menuModel(t, "", nil)
	cancelled := false
	m.slashCB.CancelSession = func() { cancelled = true }
	m.Update(ctrlZ)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}) // closes the menu
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}) // first Esc of Esc Esc
	if cancelled {
		t.Error("run cancelled by the menu's Esc plus one Esc")
	}
}

func TestBackgroundMenu_ErrorStaysInSession(t *testing.T) {
	m, calls := menuModel(t, "", errors.New("not supported here"))
	m.Update(ctrlZ)
	cmd := update(m, tuitest.Text("1"))
	if len(*calls) != 1 || isQuit(cmd) || m.DetachMessage() != "" {
		t.Fatalf("calls=%d quit=%v msg=%q", len(*calls), isQuit(cmd), m.DetachMessage())
	}
	tl := m.sessions["main"].Timeline
	if last := tl[len(tl)-1]; last.Kind != KindNotice || !strings.Contains(last.Text, "not supported here") {
		t.Errorf("last entry = %+v", last)
	}
	if m.detached {
		t.Error("model detached")
	}
	// Keys still work.
	typeRunes(m, "x")
	if m.editor.Value() != "x" {
		t.Errorf("editor = %q", m.editor.Value())
	}
}

func TestBackgroundMenu_PassesQueued(t *testing.T) {
	m, calls := menuModel(t, "", nil)
	m.pendingMessages = []string{"first", "second"}
	m.Update(ctrlZ)
	m.Update(tuitest.Text("1"))
	if len(*calls) != 1 {
		t.Fatalf("calls = %v", *calls)
	}
	q := (*calls)[0].queued
	if len(q) != 2 || q[0].Text != "first" || q[1].Text != "second" {
		t.Errorf("queued = %v", q)
	}
}

func TestBackgroundMenu_RunDoneAfterDetachSendsNothing(t *testing.T) {
	m, _ := menuModel(t, "", nil)
	m.pendingMessages = []string{"first", "second"}
	m.Update(ctrlZ)
	m.Update(tuitest.Text("1"))
	if len(m.pendingMessages) != 0 {
		t.Errorf("pendingMessages = %v", m.pendingMessages)
	}
	before := len(m.sessions["main"].Timeline)
	cmd := update(m, AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRunDone, SessionID: "main"}})
	runCmd(cmd)
	time.Sleep(50 * time.Millisecond)
	select {
	case in := <-m.inputCh:
		t.Errorf("input sent: %q", in.Text)
	default:
	}
	if got := len(m.sessions["main"].Timeline); got != before {
		t.Errorf("timeline grew from %d to %d", before, got)
	}
}

func TestBackgroundMenu_KeysIgnoredAfterDetach(t *testing.T) {
	m, _ := menuModel(t, "", nil)
	m.Update(ctrlZ)
	m.Update(tuitest.Text("1"))
	typeRunes(m, "x")
	if m.editor.Value() != "" {
		t.Errorf("editor = %q", m.editor.Value())
	}
	if cmd := update(m, tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
		t.Error("Enter after detach returned a command")
	}
}

func TestBackgroundMenu_RunEndsWhileOpen(t *testing.T) {
	m, calls := menuModel(t, "", nil)
	m.Update(ctrlZ)
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRunDone, SessionID: "main"}})
	if m.runActive() {
		t.Fatal("run still active")
	}
	cmd := update(m, tuitest.Text("1"))
	if len(*calls) != 0 || isQuit(cmd) || menuOpen(m) || m.statusMsg != nothingRunningMsg {
		t.Errorf("calls=%v quit=%v open=%v status=%q", *calls, isQuit(cmd), menuOpen(m), m.statusMsg)
	}
}

func TestBackgroundMenu_NotOverApproval(t *testing.T) {
	m, _ := menuModel(t, "", nil)
	reply := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "make"})
	m.Update(ctrlZ)
	if menuOpen(m) {
		t.Error("menu opened over an approval prompt")
	}
	requireNoReply(t, reply)
}

func TestBackgroundMenu_ApprovalArrivesWhileOpen(t *testing.T) {
	m, calls := menuModel(t, "", nil)
	m.Update(ctrlZ)
	reply := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "make"})

	// The prompt is on top: it gets the keys and the screen.
	if out := StripAnsi(m.View().Content); !strings.Contains(out, "Allow once") || strings.Contains(out, "Send this session") {
		t.Errorf("approval prompt not on top:\n%s", out)
	}
	m.Update(tuitest.Text("4")) // "Deny and steer" in the prompt, "yolo" in the menu
	if len(*calls) != 0 {
		t.Fatalf("a prompt key picked a menu row: %v", *calls)
	}
	if m.activeApproval == nil || !m.activeApproval.steering {
		t.Error("key 4 did not reach the approval prompt")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}) // leaves steering
	requireNoReply(t, reply)

	// 3 denies and stops: the prompt resolves, the menu is not touched.
	m.Update(tuitest.Text("3"))
	if len(*calls) != 0 || m.activeApproval != nil || !menuOpen(m) {
		t.Fatalf("calls=%v approval=%v menu=%v", *calls, m.activeApproval, menuOpen(m))
	}
	if d := <-reply; d.Outcome != guard.Deny {
		t.Errorf("outcome = %v", d.Outcome)
	}
	// Now the menu has the keys again.
	m.Update(tuitest.Text("1"))
	if len(*calls) != 1 || (*calls)[0].policy != BackgroundPark {
		t.Errorf("calls = %v", *calls)
	}
}

func TestBackgroundMenu_PendingApprovalNotAnsweredOnDetach(t *testing.T) {
	m, _ := menuModel(t, "", nil)
	m.Update(ctrlZ)
	reply := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "make"})
	// Reach the menu's pick directly: the frontend, not the model, answers.
	m.pickBackground(BackgroundPark)
	requireNoReply(t, reply)
	if m.activeApproval == nil {
		t.Error("approval was dropped")
	}
}
