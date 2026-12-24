package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var enterKey = tea.KeyPressMsg{Code: tea.KeyEnter}

// parkedHist is the history of a session parked at shell call t1.
func parkedHist() []common.Message {
	return []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "shell", InputJSON: `{"command":"make"}`}}},
	}
}

// parkedModel returns a model that shows the parked session "p1", as runTUI
// sets it up for --session.
func parkedModel(t *testing.T) *Model {
	t.Helper()
	m := New(NewFrontend(), "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.LoadResumedSession("p1", parkedHist(), nil)
	m.parkPending = true
	return m
}

// sentInputs runs cmd and returns the inputs it sends to the agent. It waits
// for want inputs, and then a moment for more.
func sentInputs(m *Model, cmd tea.Cmd, want int) []agent.UserInput {
	runCmd(cmd)
	var got []agent.UserInput
	for {
		wait := 50 * time.Millisecond
		if len(got) < want {
			wait = 5 * time.Second
		}
		select {
		case in := <-m.inputCh:
			got = append(got, in)
		case <-time.After(wait):
			return got
		}
	}
}

// requireParkedRun checks that cmd starts the resumed run: one input with only
// ResumeParked set, a run in flight, and no user message in the chat.
func requireParkedRun(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	got := sentInputs(m, cmd, 1)
	if len(got) != 1 || !got[0].ResumeParked || got[0].Text != "" || got[0].Compact {
		t.Fatalf("inputs = %+v, want one ResumeParked", got)
	}
	if !m.runActive() || !m.mainSession().InFlight || !m.spinner.Active() {
		t.Errorf("active %v, in flight %v, spinner %v; want a run in flight", m.runActive(), m.mainSession().InFlight, m.spinner.Active())
	}
	users := 0
	for _, e := range m.mainSession().Timeline {
		if e.Kind == KindUser {
			users++
		}
	}
	if users != 1 { // "go", from the file
		t.Errorf("%d user entries, want 1", users)
	}
}

func requireNoInput(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if got := sentInputs(m, cmd, 0); len(got) != 0 {
		t.Fatalf("inputs = %+v, want none", got)
	}
}

func runDone(m *Model) tea.Cmd {
	return update(m, AgentEventMsg{SessionID: m.mainID, Ev: agent.Event{Kind: agent.EventRunDone, SessionID: m.mainID}})
}

func TestParkedRun_StartsOnceAtStartup(t *testing.T) {
	m := parkedModel(t)
	requireParkedRun(t, m, m.Init())
	requireNoInput(t, m, m.Init())
	requireNoInput(t, m, update(m, tea.KeyPressMsg{Code: tea.KeyUp}))
}

func TestParkedRun_NotForAnIdleSession(t *testing.T) {
	m := New(NewFrontend(), "p1")
	m.LoadResumedSession("p1", parkedHist()[:1], nil)
	requireNoInput(t, m, m.Init())
	if m.runActive() {
		t.Error("run active")
	}
}

// resumeFromBrowser opens /resume in m, picks the only session, whose loaded
// form is s, and returns the command.
func resumeFromBrowser(m *Model, s *session.Session) tea.Cmd {
	m.SetSlashCallbacks(SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) { return []session.Listing{{ID: s.ID, Title: "x"}}, nil },
		ResumeSession: func(session.Listing) (*session.Session, []*session.Session, error) {
			return s, nil, nil
		},
	})
	typeRunes(m, "/resume")
	m.Update(enterKey)
	return update(m, enterKey)
}

func TestParkedRun_StartsAfterResumeInTUI(t *testing.T) {
	m := New(NewFrontend(), "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	s := session.NewSession("p1", "/r", "m", "c")
	s.History = parkedHist()
	s.Parked = &session.Parked{ToolUseID: "t1"}
	requireParkedRun(t, m, resumeFromBrowser(m, s))
	if m.mainID != "p1" {
		t.Errorf("mainID = %q", m.mainID)
	}
	requireNoInput(t, m, runDone(m))
	if m.runActive() {
		t.Error("run active after RunDone")
	}

	// A session that is not parked starts nothing.
	idle := session.NewSession("p2", "/r", "m", "c")
	requireNoInput(t, m, resumeFromBrowser(m, idle))
	if m.runActive() {
		t.Error("run active for a session that is not parked")
	}
}

// While the call waits, nothing may start a request: the API rejects a
// history with open tool calls.
func TestParkedRun_InputWaitsForTheRun(t *testing.T) {
	m := parkedModel(t)
	requireParkedRun(t, m, m.Init())

	typeRunes(m, "first")
	requireNoInput(t, m, update(m, enterKey))
	if got := drainSteer(m.steerCh); got != "first" {
		t.Errorf("steer = %q, want the first message", got)
	}
	typeRunes(m, "second")
	requireNoInput(t, m, update(m, enterKey))
	if len(m.pendingMessages) != 1 || m.pendingMessages[0] != "second" {
		t.Errorf("queued = %v, want the second message", m.pendingMessages)
	}
	typeRunes(m, "/compact")
	requireNoInput(t, m, update(m, enterKey))
	if m.statusMsg != "/compact: wait for the run to finish, or /cancel it" {
		t.Errorf("status = %q, want /compact refused", m.statusMsg)
	}
}

func TestParkedRun_NotStartedAgain(t *testing.T) {
	t.Run("ends or parks again", func(t *testing.T) {
		m := parkedModel(t)
		requireParkedRun(t, m, m.Init())
		requireNoInput(t, m, runDone(m))
		requireNoInput(t, m, update(m, tea.KeyPressMsg{Code: tea.KeyUp}))
		if m.runActive() {
			t.Error("run active")
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		m := parkedModel(t)
		cancels := 0
		m.SetSlashCallbacks(SlashCallbacks{CancelSession: func() { cancels++ }})
		requireParkedRun(t, m, m.Init())
		esc := tea.KeyPressMsg{Code: tea.KeyEscape}
		m.Update(esc)
		requireNoInput(t, m, update(m, esc))
		if cancels != 1 {
			t.Fatalf("Esc Esc cancelled %d times, want 1", cancels)
		}
		requireNoInput(t, m, runDone(m))
		requireNoInput(t, m, update(m, esc))
		if m.runActive() {
			t.Error("run active")
		}
	})
}

// wizardOverParked opens the startup wizard, one step before Save, over a
// parked session. onSave runs on Save.
func wizardOverParked(t *testing.T, onSave func(*Model)) *Model {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := parkedModel(t)
	m.SetActiveModel("", "", 0)
	m.ShowStartupWizard(WizardOptions{Path: filepath.Join(home, ".gohome", "settings.json")},
		func(string, []string) { onSave(m) }, nil)
	w := m.activeModal.(*ConfigWizard)
	w.wire, w.baseURL, w.keySource, w.modelName, w.ctxWindow, w.configName = "anthropic", "http://x", "none", "m", 8000, "c"
	w.step = wizardStepConfirm
	w.buildStep()
	requireNoInput(t, m, m.Init())
	return m
}

func TestParkedRun_WaitsForTheWizard(t *testing.T) {
	m := wizardOverParked(t, func(m *Model) { m.SetActiveModel("c", "m", 8000) })
	requireNoInput(t, m, update(m, enterKey)) // Save; the denylist offer is open
	if m.activeModal == nil {
		t.Fatal("the wizard closed on Save")
	}
	var cmd tea.Cmd
	for i := 0; i < 5 && m.activeModal != nil; i++ {
		cmd = update(m, enterKey)
	}
	if m.activeModal != nil {
		t.Fatal("the wizard did not close")
	}
	requireParkedRun(t, m, cmd)
}

// Without a working model the call keeps waiting, and nothing else may run.
func TestParkedRun_NoWorkingModel(t *testing.T) {
	m := wizardOverParked(t, func(*Model) {}) // the model could not be activated
	requireNoInput(t, m, update(m, enterKey))
	for i := 0; i < 5 && m.activeModal != nil; i++ {
		requireNoInput(t, m, update(m, enterKey))
	}
	if m.activeModal != nil || m.runActive() {
		t.Fatalf("modal %T, active %v; want the idle editor", m.activeModal, m.runActive())
	}

	typeRunes(m, "hello")
	requireNoInput(t, m, update(m, enterKey))
	if m.editor.Value() != "hello" || m.statusMsg != parkNeedsModelMsg {
		t.Errorf("editor %q, status %q; want the text kept and the reason shown", m.editor.Value(), m.statusMsg)
	}
	m.editor.SetValue("")
	typeRunes(m, "/compact")
	requireNoInput(t, m, update(m, enterKey))
	if m.statusMsg != parkNeedsModelMsg {
		t.Errorf("status = %q, want /compact refused", m.statusMsg)
	}

	m.SetSlashCallbacks(SlashCallbacks{SetModel: func(string) (string, int, error) { return "m", 8000, nil }})
	typeRunes(m, "/model c")
	requireParkedRun(t, m, update(m, enterKey))
}

func TestParkedRun_DroppedWithItsSession(t *testing.T) {
	m := wizardOverParked(t, func(*Model) {})
	for i := 0; i < 6 && m.activeModal != nil; i++ {
		m.Update(enterKey) // Save, then the denylist offer
	}
	if m.activeModal != nil || !m.parkPending {
		t.Fatalf("modal %T, park pending %v; want the wizard closed and the call waiting", m.activeModal, m.parkPending)
	}
	m.SetSlashCallbacks(SlashCallbacks{
		NewSession: func() (string, error) { return "n1", nil },
		SetModel:   func(string) (string, int, error) { return "m", 8000, nil },
	})
	m.handleSlashCommand("/new")
	if m.mainID != "n1" {
		t.Fatalf("mainID = %q, want n1", m.mainID)
	}
	typeRunes(m, "/model c")
	requireNoInput(t, m, update(m, enterKey))
	if m.runActive() {
		t.Error("run active in the new session")
	}
}

// A message that was submitted just before the terminal went away, and whose
// command did not run yet, goes to the background run, once.
func TestHandover(t *testing.T) {
	m := New(NewFrontend(), "main")
	typeRunes(m, "one")
	cmd := update(m, enterKey)
	m.pendingMessages = []string{"two", "three"}
	q, active := m.Handover()
	if !active {
		t.Fatal("no run active after a message was submitted")
	}
	if len(q) != 2 || q[0].Text != "one" || q[1].Text != "two\nthree" {
		t.Errorf("queued = %+v, want one, then two and three as one message", q)
	}
	requireNoInput(t, m, cmd)
	if q, _ := m.Handover(); len(q) != 0 {
		t.Errorf("queued = %+v on the second call, want none", q)
	}

	// A message the agent already has is not sent again.
	m = New(NewFrontend(), "main")
	typeRunes(m, "one")
	if got := sentInputs(m, update(m, enterKey), 1); len(got) != 1 || got[0].Text != "one" {
		t.Fatalf("inputs = %+v", got)
	}
	if q, _ := m.Handover(); len(q) != 0 {
		t.Errorf("queued = %+v, want none", q)
	}

	// Nothing is running.
	runDone(m)
	if _, active := m.Handover(); active {
		t.Error("active after the run ended")
	}
}

func TestCachedSudoPassword(t *testing.T) {
	m := New(nil, "")
	m.sudoPasswordCache = "pw"
	if got := m.CachedSudoPassword(); got != "" {
		t.Errorf("caching off: %q, want none", got)
	}
	m.settings.CacheSudoPassword = true
	if got := m.CachedSudoPassword(); got != "pw" {
		t.Errorf("caching on: %q, want pw", got)
	}
}

// After a detach the program is on its way out. A late event must not take an
// unread steer from the agent, and input must not change anything.
func TestDetachedModel_IgnoresEverything(t *testing.T) {
	m, _ := menuModel(t, nil)
	typeRunes(m, "steer me")
	m.Update(enterKey)
	if m.mainSession().PendingSteer != "steer me" {
		t.Fatalf("PendingSteer = %q", m.mainSession().PendingSteer)
	}
	m.Update(ctrlZ)
	if cmd := update(m, tea.KeyPressMsg{Code: '1', Text: "1"}); !isQuit(cmd) {
		t.Fatal("not detached")
	}
	entries := len(m.mainSession().Timeline)

	reply := make(chan guard.ApprovalDecision, 1)
	for _, msg := range []tea.Msg{
		AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventRunDone, SessionID: "main"}},
		AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventTokenDelta, TextDelta: "x"}},
		AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventNotice, Notice: "x"}},
		tuitest.Text("x"),
		enterKey,
		tea.PasteMsg{Content: "pasted"},
		tea.PasteMsg{},
		clipboardPasteMsg{},
		tea.MouseClickMsg{Button: tea.MouseLeft},
		tea.MouseWheelMsg{Button: tea.MouseWheelUp},
		ExternalEditorMsg{Content: "edited"},
		ApprovalReqMsg{Req: guard.ApprovalRequest{SessionID: "main", Tool: "shell"}, Reply: reply},
	} {
		if cmd := update(m, msg); cmd != nil {
			t.Errorf("%T returned a command", msg)
		}
	}
	if m.editor.Value() != "" {
		t.Errorf("editor = %q, want empty", m.editor.Value())
	}
	if n := len(m.mainSession().Timeline); n != entries {
		t.Errorf("timeline has %d entries, want %d", n, entries)
	}
	if m.wheelDelta != 0 || !m.mouseHintUntil.IsZero() {
		t.Error("a mouse event was handled")
	}
	requireNoReply(t, reply)
	if got := drainSteer(m.steerCh); got != "steer me" {
		t.Errorf("steer channel = %q, want the unread message", got)
	}
}

func TestBackgroundMenu_NotOverOverlay(t *testing.T) {
	m, calls := menuModel(t, nil)
	m.handleSlashCommand("/help")
	m.Update(ctrlZ)
	if _, ok := m.activeModal.(*HelpOverlay); !ok {
		t.Errorf("modal = %T, want the help overlay", m.activeModal)
	}
	// Reached another way, the menu still does not replace the overlay.
	m.openBackgroundMenu()
	if m.backgroundMenuOpen() || len(*calls) != 0 {
		t.Errorf("menu open %v, calls %v", m.backgroundMenuOpen(), *calls)
	}
}

// An open prompt, also at the sudo password, gets no answer from the Model when
// the terminal goes away: the frontend applies the background policy to it.
func TestHandover_LeavesOpenPromptUnanswered(t *testing.T) {
	m, _ := menuModel(t, nil)
	reply := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "sudo make", NeedsSudoPassword: true})
	m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	if !m.activeApproval.sudoStage {
		t.Fatal("the sudo password dialog is not open")
	}
	if _, active := m.Handover(); !active {
		t.Error("no run active")
	}
	requireNoReply(t, reply)
}

// The key that opened a parked session, or one typed for the viewer, must not
// answer the approval prompt that is shown again.
func TestParkedPrompt_DropsEarlyKeys(t *testing.T) {
	ask := func(m *Model) chan guard.ApprovalDecision {
		return sendReq(m, guard.ApprovalRequest{SessionID: m.mainID, Tool: "shell", SuggestedPattern: "make",
			Input: []byte(`{"command":"make"}`)})
	}
	// atStartup is --resume, --session and a take-over: runTUI does the same
	// for all of them.
	atStartup := func(t *testing.T) (*Model, *time.Time) {
		m := parkedModel(t)
		now := menuClock(m)
		m.Init()
		return m, now
	}
	inTUI := func(t *testing.T) (*Model, *time.Time) {
		m := New(NewFrontend(), "main")
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		now := menuClock(m)
		s := session.NewSession("p1", "/r", "m", "c")
		s.History = parkedHist()
		s.Parked = &session.Parked{ToolUseID: "t1"}
		resumeFromBrowser(m, s)
		return m, now
	}
	for name, open := range map[string]func(*testing.T) (*Model, *time.Time){"startup": atStartup, "/resume": inTUI} {
		for _, c := range []struct {
			name string
			key  tea.KeyPressMsg
			want guard.ApprovalOutcome
		}{
			{"1", tuitest.Text("1"), guard.AllowOnce},
			{"2", tuitest.Text("2"), guard.AllowAlways},
			{"Enter", enterKey, guard.AllowOnce},
		} {
			t.Run(name+", "+c.name, func(t *testing.T) {
				m, now := open(t)
				reply := ask(m)
				for _, k := range []tea.KeyPressMsg{downKey, tuitest.Text("v"), tuitest.Text("4"), c.key, escKey} {
					update(m, k)
				}
				*now = now.Add(time.Second - time.Millisecond)
				update(m, c.key)
				if len(reply) != 0 || m.activeApproval == nil || m.activeApproval.selected != 0 || m.activeApproval.steering {
					t.Fatal("a key in the first second had an effect")
				}
				*now = now.Add(time.Millisecond)
				update(m, c.key)
				if len(reply) != 1 || (<-reply).Outcome != c.want {
					t.Fatal("the key had no effect after the first second")
				}
				// The next prompt takes keys at once.
				reply = ask(m)
				update(m, c.key)
				if len(reply) != 1 {
					t.Error("the second prompt dropped the key")
				}
			})
		}
	}
	t.Run("Ctrl+C works at once", func(t *testing.T) {
		m, _ := atStartup(t)
		reply := ask(m)
		update(m, ctrlCKey)
		if len(reply) != 1 || (<-reply).Outcome != guard.Deny {
			t.Error("Ctrl+C did not dismiss the prompt")
		}
	})
	t.Run("password prompt", func(t *testing.T) {
		m, now := atStartup(t)
		reply := sendReq(m, guard.ApprovalRequest{SessionID: "p1", Tool: "shell", NeedsSudoPassword: true, PasswordOnly: true,
			Input: []byte(`{"command":"sudo make"}`)})
		update(m, tuitest.Text("1"))
		update(m, tea.PasteMsg{Content: "2"})
		update(m, enterKey)
		if got := m.activeApproval.passwordInput.Value(); got != "" || len(reply) != 0 {
			t.Errorf("password field = %q, replies %d; want none", got, len(reply))
		}
		*now = now.Add(time.Second)
		update(m, tuitest.Text("x"))
		if got := m.activeApproval.passwordInput.Value(); got != "x" {
			t.Errorf("password field = %q, want x", got)
		}
	})
	t.Run("a normal run takes keys at once", func(t *testing.T) {
		m, _ := menuModel(t, nil)
		reply := ask(m)
		update(m, tuitest.Text("1"))
		if len(reply) != 1 {
			t.Error("the key was dropped")
		}
	})
	t.Run("the run after the parked one takes keys at once", func(t *testing.T) {
		m, now := atStartup(t)
		runDone(m) // it ended without a prompt
		typeRunes(m, "go on")
		update(m, enterKey)
		*now = now.Add(time.Second)
		reply := ask(m)
		update(m, tuitest.Text("1"))
		if len(reply) != 1 {
			t.Error("the key was dropped")
		}
	})
}

// Ctrl+C at the parked call that is shown again leaves it parked and quits
// (follow-up 80, ADR-033). Any other prompt is denied, as before.
func TestParkedPrompt_CtrlCParksAgain(t *testing.T) {
	setup := func(t *testing.T) (*Model, *int) {
		m := New(NewFrontend(), "p1")
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		s := session.NewSession("p1", "/r", "m", "c")
		s.History = parkedHist()
		s.Parked = &session.Parked{ToolUseID: "t1"}
		m.ShowResumed(s, nil)
		parks := 0
		m.SetSlashCallbacks(SlashCallbacks{Park: func() { parks++ }})
		requireParkedRun(t, m, m.Init())
		return m, &parks
	}
	req := func(id string) guard.ApprovalRequest {
		r := bgShellReq
		r.SessionID, r.ToolUseID = "p1", id
		return r
	}
	t.Run("the parked call", func(t *testing.T) {
		m, parks := setup(t)
		reply := sendReq(m, req("t1"))
		if v := viewText(m); !strings.Contains(v, "Ctrl+C: not now") {
			t.Errorf("the prompt does not name the key:\n%s", v)
		}
		if cmd := update(m, ctrlCKey); !isQuit(cmd) || *parks != 1 || !m.detached {
			t.Errorf("quit %v, parks %d, detached %v", isQuit(cmd), *parks, m.detached)
		}
		requireNoReply(t, reply)
	})
	t.Run("a parked question", func(t *testing.T) {
		m, parks := setup(t)
		ch := sendQuestion(m, "p1", qDatabase)
		if v := viewText(m); !strings.Contains(v, "Ctrl+C: not now") {
			t.Errorf("the prompt does not name the key:\n%s", v)
		}
		if cmd := update(m, ctrlCKey); !isQuit(cmd) || *parks != 1 || len(ch) != 0 {
			t.Errorf("quit %v, parks %d, replies %d", isQuit(cmd), *parks, len(ch))
		}
	})
	t.Run("a later call", func(t *testing.T) {
		m, parks := setup(t)
		reply := sendReq(m, req("t2"))
		if v := viewText(m); strings.Contains(v, "not now") {
			t.Errorf("a normal prompt offers to park:\n%s", v)
		}
		m.Update(ctrlCKey)
		if d := requireReply(t, reply); d.Outcome != guard.Deny || *parks != 0 {
			t.Errorf("outcome %v, parks %d; want a deny", d.Outcome, *parks)
		}
	})
}
