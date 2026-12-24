package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var ctrlZ = tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl}

// bgCall records a call of the Background callback.
type bgCall struct {
	policy BackgroundPolicy
	queued []agent.UserInput
}

// menuModel returns a model with a run going and a Background callback that
// records its calls and returns err.
func menuModel(t *testing.T, err error) (*Model, *[]bgCall) {
	t.Helper()
	m := New(NewFrontend(), "")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	calls := &[]bgCall{}
	m.SetSlashCallbacks(SlashCallbacks{Background: func(p BackgroundPolicy, q []agent.UserInput) error {
		*calls = append(*calls, bgCall{p, q})
		return err
	}})
	typeRunes(m, "start")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.runActive() {
		t.Fatal("no run active")
	}
	m.lastInputAt = time.Time{} // typed long before the test goes on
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

func TestBackgroundMenu_CtrlZIdleShowsStatus(t *testing.T) {
	m := New(nil, "")
	m.SetSlashCallbacks(SlashCallbacks{Background: func(BackgroundPolicy, []agent.UserInput) error {
		t.Fatal("callback called")
		return nil
	}})
	m.Update(ctrlZ)
	if m.backgroundMenuOpen() || m.statusMsg != nothingRunningMsg {
		t.Errorf("open=%v status=%q", m.backgroundMenuOpen(), m.statusMsg)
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
	m, _ := menuModel(t, nil)
	m.handleSlashCommand("/background")
	if !m.backgroundMenuOpen() {
		t.Fatal("menu not open")
	}
	out := StripAnsi(m.View().Content)
	if !strings.Contains(out, "gohome keeps running here. The shell prompt does not come back.") {
		t.Errorf("view lacks the terminal note:\n%s", out)
	}
}

func TestBackgroundMenu_ChoicesCallCallback(t *testing.T) {
	for key, want := range map[string]BackgroundPolicy{"1": BackgroundPark, "3": BackgroundAuto, "4": BackgroundYolo, "2": BackgroundDeny} {
		m, calls := menuModel(t, nil)
		m.Update(ctrlZ)
		cmd := update(m, tuitest.Text(key))
		if len(*calls) != 1 || (*calls)[0].policy != want || len((*calls)[0].queued) != 0 {
			t.Errorf("key %s: calls = %v, want %s without a message", key, *calls, want)
		}
		if !isQuit(cmd) {
			t.Errorf("key %s: the TUI did not quit", key)
		}
	}
}

func TestBackgroundMenu_EnterAndArrows(t *testing.T) {
	m, calls := menuModel(t, nil)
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
		m, calls := menuModel(t, nil)
		set(m)
		m.Update(ctrlZ)
		m.Update(tuitest.Text("2"))
		if len(*calls) != 0 || !m.backgroundMenuOpen() {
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

func TestBackgroundMenu_EscDoesNotCountTowardsCancel(t *testing.T) {
	m, _ := menuModel(t, nil)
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
	m, calls := menuModel(t, errors.New("not supported here"))
	m.Update(ctrlZ)
	cmd := update(m, tuitest.Text("1"))
	if len(*calls) != 1 || isQuit(cmd) {
		t.Fatalf("calls=%d quit=%v", len(*calls), isQuit(cmd))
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
	m, calls := menuModel(t, nil)
	m.pendingMessages = []string{"first", "second"}
	m.Update(ctrlZ)
	m.Update(tuitest.Text("1"))
	if len(*calls) != 1 {
		t.Fatalf("calls = %v", *calls)
	}
	// One message, as the TUI sends them when a run ends: the model must see
	// a correction before it acts on the message it corrects.
	q := (*calls)[0].queued
	if len(q) != 1 || q[0].Text != "first\nsecond" {
		t.Errorf("queued = %v, want one joined message", q)
	}
	if len(m.pendingMessages) != 0 {
		t.Errorf("pendingMessages = %v", m.pendingMessages)
	}
}

func TestBackgroundMenu_RunEndsWhileOpen(t *testing.T) {
	m, calls := menuModel(t, nil)
	m.Update(ctrlZ)
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRunDone, SessionID: "main"}})
	if m.runActive() {
		t.Fatal("run still active")
	}
	cmd := update(m, tuitest.Text("1"))
	if len(*calls) != 0 || isQuit(cmd) || m.backgroundMenuOpen() || m.statusMsg != nothingRunningMsg {
		t.Errorf("calls=%v quit=%v open=%v status=%q", *calls, isQuit(cmd), m.backgroundMenuOpen(), m.statusMsg)
	}
}

// menuClock gives m a clock that the test moves.
func menuClock(m *Model) *time.Time {
	now := viewerNow
	m.now = func() time.Time { return now }
	return &now
}

// A key pressed for the menu must not answer a prompt that arrives while the
// menu is open: 1, 2 and Enter would allow the call.
func TestBackgroundMenu_ApprovalArrivesWhileOpen(t *testing.T) {
	for _, c := range []struct {
		key  tea.KeyPressMsg
		want BackgroundPolicy
	}{
		{tuitest.Text("1"), BackgroundPark},
		{enterKey, BackgroundPark},
		{tuitest.Text("2"), BackgroundDeny},
		{tuitest.Text("3"), BackgroundAuto},
		{tuitest.Text("4"), BackgroundYolo},
	} {
		m, calls := menuModel(t, nil)
		m.Update(ctrlZ)
		reply := sendReq(m, bgShellReq)

		out := StripAnsi(m.View().Content)
		if !strings.Contains(out, "Send this session") || strings.Contains(out, "1  once") {
			t.Errorf("the menu is not on the screen:\n%s", out)
		}
		if !strings.Contains(out, "! 1 tool call(s) waiting for you") {
			t.Errorf("the screen does not say that a call waits:\n%s", out)
		}
		cmd := update(m, c.key)
		requireNoReply(t, reply)
		if len(*calls) != 1 || (*calls)[0].policy != c.want || !isQuit(cmd) {
			t.Errorf("key %s: calls = %v, quit %v; want %s", c.key, *calls, isQuit(cmd), c.want)
		}
	}
}

// Every way back from the menu to the session shows the held prompt. A
// repeated key does not answer it, and after a second it works as usual.
func TestBackgroundMenu_HeldPromptShownAfterClose(t *testing.T) {
	down4 := []tea.KeyPressMsg{downKey, downKey, downKey, downKey}
	for _, c := range []struct {
		name string
		keys []tea.KeyPressMsg // the last one closes the menu
		err  error             // of the callback
	}{
		{"Esc", []tea.KeyPressMsg{escKey}, nil},
		{"5", []tea.KeyPressMsg{tuitest.Text("5")}, nil},
		{"Enter on the last row", append(down4, enterKey), nil},
		{"callback fails, 1", []tea.KeyPressMsg{tuitest.Text("1")}, errors.New("no")},
		{"callback fails, 2", []tea.KeyPressMsg{tuitest.Text("2")}, errors.New("no")},
		{"callback fails, Enter", []tea.KeyPressMsg{enterKey}, errors.New("no")},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _ := menuModel(t, c.err)
			now := menuClock(m)
			m.Update(ctrlZ)
			reply := sendReq(m, bgShellReq)
			for _, k := range c.keys {
				m.Update(k)
			}
			if m.backgroundMenuOpen() || m.detached || m.activeApproval == nil {
				t.Fatalf("menu %v, detached %v, prompt %v; want the prompt only", m.backgroundMenuOpen(), m.detached, m.activeApproval != nil)
			}
			if out := StripAnsi(m.View().Content); !strings.Contains(out, "1  once") {
				t.Errorf("the prompt is not on the screen:\n%s", out)
			}
			*now = now.Add(time.Second - time.Millisecond)
			for _, k := range []tea.KeyPressMsg{c.keys[len(c.keys)-1], tuitest.Text("1"), tuitest.Text("2"), enterKey, escKey} {
				m.Update(k)
			}
			requireNoReply(t, reply)
			*now = now.Add(time.Millisecond)
			m.Update(tuitest.Text("1"))
			if d := requireReply(t, reply); d.Outcome != guard.AllowOnce {
				t.Errorf("outcome = %v", d.Outcome)
			}
		})
	}
}

// The request can also arrive just after the menu has closed. A repeated key
// must not answer it either.
func TestBackgroundMenu_PromptJustAfterClose(t *testing.T) {
	for _, err := range []error{nil, errors.New("no")} {
		m, _ := menuModel(t, err)
		now := menuClock(m)
		key := tuitest.Text("5")
		if err != nil {
			key = tuitest.Text("1")
		}
		m.Update(ctrlZ)
		m.Update(key)
		*now = now.Add(400 * time.Millisecond)
		reply := sendReq(m, bgShellReq)
		*now = now.Add(599 * time.Millisecond)
		m.Update(key)
		m.Update(tuitest.Text("1"))
		requireNoReply(t, reply)
		*now = now.Add(time.Millisecond)
		m.Update(tuitest.Text("1"))
		if d := requireReply(t, reply); d.Outcome != guard.AllowOnce {
			t.Errorf("outcome = %v", d.Outcome)
		}
		// The next prompt takes keys at once.
		reply = sendReq(m, bgShellReq)
		m.Update(tuitest.Text("1"))
		requireReply(t, reply)
	}
}

// The prompt can arrive just before Ctrl+Z. The menu does not open, so the
// key that follows was meant for the menu and must not allow the call.
func TestBackgroundMenu_CtrlZAtAPromptGuardsIt(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{tuitest.Text("1"), tuitest.Text("2"), enterKey} {
		m, calls := menuModel(t, nil)
		now := menuClock(m)
		reply := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "make", SuggestedPattern: "make"})
		m.Update(ctrlZ)
		m.Update(key)
		if m.backgroundMenuOpen() || len(*calls) != 0 {
			t.Fatalf("menu open %v, calls %v", m.backgroundMenuOpen(), *calls)
		}
		requireNoReply(t, reply)
		*now = now.Add(time.Second)
		m.Update(key)
		requireReply(t, reply)
	}
}

func TestBackgroundMenu_SeveralHeldPrompts(t *testing.T) {
	m, _ := menuModel(t, nil)
	now := menuClock(m)
	m.Update(ctrlZ)
	first := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "one"})
	second := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "two"})
	if out := StripAnsi(m.View().Content); !strings.Contains(out, "! 2 tool call(s) waiting for you") {
		t.Errorf("the screen does not say that two calls wait:\n%s", out)
	}
	m.Update(escKey)
	*now = now.Add(time.Second)
	m.Update(tuitest.Text("1"))
	requireReply(t, first)
	requireNoReply(t, second)
	m.Update(tuitest.Text("5"))
	if d := requireReply(t, second); d.Outcome != guard.DenyContinue {
		t.Errorf("second outcome = %v", d.Outcome)
	}
	if m.activeApproval != nil || len(m.promptQueue) != 0 {
		t.Error("a prompt is left")
	}
}

// Ctrl+C in the menu cancels the run, as without a held prompt.
func TestBackgroundMenu_CtrlCWithHeldPrompts(t *testing.T) {
	m, calls := menuModel(t, nil)
	cancels := 0
	m.slashCB.CancelSession = func() { cancels++ }
	m.Update(ctrlZ)
	first := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "one"})
	second := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "two"})
	m.Update(ctrlCKey)
	for _, reply := range []chan guard.ApprovalDecision{first, second} {
		if d := requireReply(t, reply); d.Outcome != guard.Deny {
			t.Errorf("outcome = %v, want deny", d.Outcome)
		}
	}
	if cancels != 1 || m.backgroundMenuOpen() || m.activeApproval != nil {
		t.Errorf("cancels %d, menu %v, prompt %v; want the run cancelled and the editor", cancels, m.backgroundMenuOpen(), m.activeApproval != nil)
	}

	// A request that was on its way when the run was cancelled. Nobody waits
	// for its answer: it goes when the run has ended.
	late := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "late"})
	m.Update(tuitest.Text("1"))
	requireNoReply(t, late)
	runDone(m)
	if d := requireReply(t, late); d.Outcome != guard.Deny || m.activeApproval != nil {
		t.Errorf("late request: %v, prompt %v; want it denied and gone", d.Outcome, m.activeApproval != nil)
	}
	if len(*calls) != 0 {
		t.Errorf("calls = %v", *calls)
	}
}

func TestBackgroundMenu_RunEndsWithHeldPrompt(t *testing.T) {
	m, calls := menuModel(t, nil)
	m.pendingMessages = []string{"next"}
	m.Update(ctrlZ)
	reply := sendReq(m, bgShellReq)
	runDone(m) // sends "next", so another run is active
	if d := requireReply(t, reply); d.Outcome != guard.Deny {
		t.Errorf("outcome = %v, want deny", d.Outcome)
	}
	if !m.backgroundMenuOpen() || !m.runActive() {
		t.Fatalf("menu %v, run %v; want the menu over the next run", m.backgroundMenuOpen(), m.runActive())
	}
	reply = sendReq(m, bgShellReq)
	m.Update(tuitest.Text("1"))
	requireNoReply(t, reply)
	if len(*calls) != 1 {
		t.Errorf("calls = %v, want one", *calls)
	}
}

// The policy decides about a held call. The Model gives no answer, also not
// from the sudo password cache.
func TestBackgroundMenu_PendingApprovalNotAnsweredOnDetach(t *testing.T) {
	m, _ := menuModel(t, nil)
	m.settings.CacheSudoPassword = true
	m.Update(ctrlZ)
	shell := sendReq(m, bgShellReq)
	sudo := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "sudo make", NeedsSudoPassword: true, PasswordOnly: true})
	m.sudoPasswordCache = "pw"
	m.Update(tuitest.Text("1"))
	if !m.detached {
		t.Fatal("not detached")
	}
	requireNoReply(t, shell)
	requireNoReply(t, sudo)
}

// With the real frontend: the agent's request gets the answer of the policy,
// and a cancel ends the wait.
func TestBackgroundMenu_HeldRequestEnds(t *testing.T) {
	type result struct {
		dec guard.ApprovalDecision
		err error
	}
	ask := func(t *testing.T, m *Model, fe *Frontend) (chan result, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		reply, done := make(chan guard.ApprovalDecision, 1), make(chan result, 1)
		req := bgShellReq
		m.Update(ctrlZ)
		m.Update(ApprovalReqMsg{Req: req, Reply: reply})
		go func() {
			dec, err := fe.awaitDecision(ctx, req, reply)
			done <- result{dec, err}
		}()
		return done, cancel
	}
	wait := func(t *testing.T, done chan result) result {
		t.Helper()
		select {
		case r := <-done:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("the request got no answer")
			return result{}
		}
	}
	for key, want := range map[string]struct {
		outcome guard.ApprovalOutcome
		err     error
	}{
		"1": {"", tools.ErrParked},
		"2": {guard.Refuse, nil},
		"3": {guard.Refuse, nil},
		"4": {guard.AllowOnce, nil},
	} {
		t.Run("key "+key, func(t *testing.T) {
			fe := NewFrontend()
			m, _ := menuModel(t, nil)
			m.slashCB.Background = func(p BackgroundPolicy, q []agent.UserInput) error {
				fe.Detach(p, q, "")
				return nil
			}
			done, _ := ask(t, m, fe)
			m.Update(tuitest.Text(key))
			if r := wait(t, done); r.dec.Outcome != want.outcome || !errors.Is(r.err, want.err) {
				t.Errorf("answer = %+v, want %+v", r, want)
			}
		})
	}
	t.Run("Ctrl+C", func(t *testing.T) {
		m, _ := menuModel(t, nil)
		done, cancel := ask(t, m, NewFrontend())
		m.slashCB.CancelSession = cancel
		m.Update(ctrlCKey)
		if r := wait(t, done); r.dec.Outcome != guard.Deny {
			t.Errorf("answer = %+v, want deny", r)
		}
	})
}

func TestBackgroundMenu_Panel(t *testing.T) {
	m, _ := menuModel(t, nil)
	pressKey(m, ctrlZ)
	out := viewText(m)
	for _, row := range [][]string{
		{"━━ Send this session to the background ━"},
		{"  When a tool call needs your approval:"},
		{" › 1  Park             stop and wait for me to resume"},
		{"   2  Carry on, deny   refuse it, the model tries another way"},
		{"   3  Carry on, auto   the classifier decides, else refuse"},
		{"   4  Carry on, yolo   allow everything"},
		{"   5  Back to the session"},
		{"  gohome keeps running here. The shell prompt does not come back."},
		{"  ↑↓ choose · Enter confirm · Esc back to the session"},
	} {
		if rowWith(out, row...) == "" {
			t.Errorf("no row %q:\n%s", row, out)
		}
	}
	for _, w := range []int{24, 44, 80} {
		for h := 9; h <= 24; h++ {
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			lines := strings.Split(viewText(m), "\n")
			if len(lines) > h {
				t.Errorf("%dx%d: %d lines", w, h, len(lines))
			}
			for _, l := range lines {
				if VisualWidth(l) > w {
					t.Errorf("%dx%d: line too wide: %q", w, h, l)
				}
			}
		}
	}
}

// A row that is not on the screen must not be picked.
func TestBackgroundMenu_LowWindow(t *testing.T) {
	for h := 3; h <= 12; h++ {
		m, picked := menuModel(t, nil)
		pressKey(m, ctrlZ)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: h})
		out := viewText(m)
		if !m.activeModal.(*BackgroundMenu).low {
			for _, row := range []string{"1  Park", "4  Carry on, yolo", "5  Back to the session"} {
				if rowWith(out, row) == "" {
					t.Errorf("height %d: no row %q and no note:\n%s", h, row, out)
				}
			}
			continue
		}
		if h >= 10 {
			t.Errorf("height %d: too low already:\n%s", h, out)
		}
		if h >= 5 && rowWith(out, lowWindowText) == "" {
			t.Errorf("height %d: the menu does not say that the window is too low:\n%s", h, out)
		}
		typeRunes(m, "14")
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if len(*picked) > 0 || !m.backgroundMenuOpen() {
			t.Fatalf("height %d: picked %v, menu open %v", h, *picked, m.backgroundMenuOpen())
		}
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		if out := viewText(m); rowWith(out, " › 1  Park") == "" {
			t.Errorf("height %d: the menu does not come back:\n%s", h, out)
		}
		m.Update(tea.WindowSizeMsg{Width: 80, Height: h})
		m.View()
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.backgroundMenuOpen() {
			t.Errorf("height %d: Esc does not close the menu", h)
		}
	}
}
