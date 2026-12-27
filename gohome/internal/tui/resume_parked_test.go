package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var enterKey = tea.KeyPressMsg{Code: tea.KeyEnter}

func parkedHist() []common.Message {
	return []common.Message{textMsg(common.RoleUser, "go"), callMsg("t1", "shell", `{"command":"make"}`)}
}

func parkedModel(t *testing.T) *Model {
	t.Helper()
	m := New(NewFrontend(), "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.LoadResumedSession("p1", parkedHist(), nil)
	m.parkPending = true
	return m
}

func runBubble(t *testing.T, name string, f func(t *testing.T)) {
	t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
}

func sentInputs(m *Model, cmd tea.Cmd) []agent.UserInput {
	runCmd(cmd)
	var got []agent.UserInput
	for {
		select {
		case in := <-m.inputCh:
			got = append(got, in)
		case <-time.After(time.Minute):
			return got
		}
	}
}

func requireParkedRun(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	got := sentInputs(m, cmd)
	if len(got) != 1 || !got[0].ResumeParked || got[0].Text != "" || got[0].Compact {
		t.Fatalf("inputs = %+v, want one ResumeParked", got)
	}
	if m.run != runRunning {
		t.Errorf("run state %v; want a running run", m.run)
	}
	users := 0
	for _, e := range m.mainSession().Timeline {
		if e.Kind == KindUser {
			users++
		}
	}
	if users != 1 {
		t.Errorf("%d user entries, want 1", users)
	}
}

func requireNoInput(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if got := sentInputs(m, cmd); len(got) != 0 {
		t.Fatalf("inputs = %+v, want none", got)
	}
}

func runDone(m *Model) tea.Cmd {
	return update(m, AgentEventMsg{SessionID: m.mainID, Ev: agent.Event{Kind: agent.EventRunDone, SessionID: m.mainID}})
}

func TestParkedRun_StartsOnceAtStartup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := parkedModel(t)
		requireParkedRun(t, m, m.Init())
		requireNoInput(t, m, m.Init())
		requireNoInput(t, m, update(m, tea.KeyPressMsg{Code: tea.KeyUp}))
	})
}

func TestParkedRun_NotForAnIdleSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New(NewFrontend(), "p1")
		m.LoadResumedSession("p1", parkedHist()[:1], nil)
		requireNoInput(t, m, m.Init())
		if m.runActive() {
			t.Error("run active")
		}
	})
}

func resumeFromBrowser(m *Model, s *session.Session, children ...*session.Session) tea.Cmd {
	m.SetSlashCallbacks(SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) { return []session.Listing{{ID: s.ID, Title: "x"}}, nil },
		ResumeSession: func(session.Listing) (*session.Session, []*session.Session, error) {
			return s, children, nil
		},
	})
	submit(m, "/resume")
	return update(m, enterKey)
}

func TestParkedRun_StartsAfterResumeInTUI(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New(NewFrontend(), "main")
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		requireParkedRun(t, m, resumeFromBrowser(m, parkedSession()))
		if m.mainID != "p1" {
			t.Errorf("mainID = %q", m.mainID)
		}
		requireNoInput(t, m, runDone(m))
		if m.runActive() {
			t.Error("run active after RunDone")
		}

		idle := session.NewSession("p2", "/r", "m", "c")
		requireNoInput(t, m, resumeFromBrowser(m, idle))
		if m.runActive() {
			t.Error("run active for a session that is not parked")
		}
	})
}

func TestParkedRun_InputWaitsForTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := parkedModel(t)
		requireParkedRun(t, m, m.Init())

		typeRunes(m, "first")
		requireNoInput(t, m, update(m, enterKey))
		if got := drainSteer(m.steerCh); got != "first" {
			t.Errorf("steer = %q, want the first message", got)
		}
		typeRunes(m, "second")
		requireNoInput(t, m, update(m, enterKey))
		if len(m.pendingMessages) != 1 || m.pendingMessages[0].text != "second" {
			t.Errorf("queued = %v, want the second message", m.queuedTexts())
		}
		typeRunes(m, "/compact")
		requireNoInput(t, m, update(m, enterKey))
		if m.statusMsg != "/compact: wait for the run to finish, or /cancel it" {
			t.Errorf("status = %q, want /compact refused", m.statusMsg)
		}
	})
}

func TestParkedRun_NotStartedAgain(t *testing.T) {
	runBubble(t, "ends or parks again", func(t *testing.T) {
		m := parkedModel(t)
		requireParkedRun(t, m, m.Init())
		requireNoInput(t, m, runDone(m))
		requireNoInput(t, m, update(m, tea.KeyPressMsg{Code: tea.KeyUp}))
		if m.runActive() {
			t.Error("run active")
		}
	})
	runBubble(t, "cancelled", func(t *testing.T) {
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
	synctest.Test(t, func(t *testing.T) {
		m := wizardOverParked(t, func(m *Model) { m.SetActiveModel("c", "m", 8000) })
		requireNoInput(t, m, update(m, enterKey))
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
	})
}

func TestParkedRun_NoWorkingModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := wizardOverParked(t, func(*Model) {})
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
	})
}

func TestParkedRun_DroppedWithItsSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := wizardOverParked(t, func(*Model) {})
		for i := 0; i < 6 && m.activeModal != nil; i++ {
			m.Update(enterKey)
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
	})
}

func TestHandover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New(NewFrontend(), "main")
		typeRunes(m, "one")
		cmd := update(m, enterKey)
		m.SetPendingMessages([]string{"two", "three"})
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

		m = New(NewFrontend(), "main")
		typeRunes(m, "one")
		if got := sentInputs(m, update(m, enterKey)); len(got) != 1 || got[0].Text != "one" {
			t.Fatalf("inputs = %+v", got)
		}
		if q, _ := m.Handover(); len(q) != 0 {
			t.Errorf("queued = %+v, want none", q)
		}

		runDone(m)
		if _, active := m.Handover(); active {
			t.Error("active after the run ended")
		}

		m = New(NewFrontend(), "main")
		submit(m, "one")
		m.cancelRun()
		submit(m, "two")
		if q, active := m.Handover(); !active || len(q) != 1 || q[0].Text != "two" {
			t.Errorf("queued = %+v, active %v; want only two, not the cancelled message", q, active)
		}
	})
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
		ApprovalReqOn(guard.ApprovalRequest{SessionID: "main", Tool: "shell"}, reply),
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
	m.openBackgroundMenu()
	if m.backgroundMenuOpen() || len(*calls) != 0 {
		t.Errorf("menu open %v, calls %v", m.backgroundMenuOpen(), *calls)
	}
}

func TestHandover_LeavesOpenPromptUnanswered(t *testing.T) {
	m, _ := menuModel(t, nil)
	reply := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "sudo make", NeedsSudoPassword: true})
	m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	if m.activeApproval.stage != stagePassword {
		t.Fatal("the sudo password dialog is not open")
	}
	if _, active := m.Handover(); !active {
		t.Error("no run active")
	}
	requireNoReply(t, reply)
}

func TestParkedPrompt_DropsEarlyKeys(t *testing.T) {
	ask := func(m *Model) chan guard.ApprovalDecision {
		return sendReq(m, guard.ApprovalRequest{SessionID: m.mainID, Tool: "shell", SuggestedPattern: "make",
			Input: []byte(`{"command":"make"}`)})
	}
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
		resumeFromBrowser(m, parkedSession())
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
				if len(reply) != 0 || m.activeApproval == nil || m.activeApproval.selected != 0 || m.activeApproval.stage == stageSteer {
					t.Fatal("a key in the first second had an effect")
				}
				*now = now.Add(time.Millisecond)
				update(m, c.key)
				if len(reply) != 1 || (<-reply).Outcome != c.want {
					t.Fatal("the key had no effect after the first second")
				}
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
		runDone(m)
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

func TestParkedPrompt_CtrlCParksAgain(t *testing.T) {
	setup := func(t *testing.T) (*Model, *int) {
		m := New(NewFrontend(), "p1")
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m.ShowResumed(parkedSession(), nil)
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
	runBubble(t, "the parked call", func(t *testing.T) {
		m, parks := setup(t)
		reply := sendReq(m, req("t1"))
		if v := viewText(m); !strings.Contains(v, "Ctrl+C not now") {
			t.Errorf("the prompt does not name the key:\n%s", v)
		}
		if cmd := update(m, ctrlCKey); !isQuit(cmd) || *parks != 1 || !m.leaving {
			t.Errorf("quit %v, parks %d, detached %v", isQuit(cmd), *parks, m.leaving)
		}
		requireNoReply(t, reply)
	})
	runBubble(t, "a parked question", func(t *testing.T) {
		m, parks := setup(t)
		ch := sendQuestion(m, "p1", qDatabase)
		if v := viewText(m); !strings.Contains(v, "Ctrl+C not now") {
			t.Errorf("the prompt does not name the key:\n%s", v)
		}
		if cmd := update(m, ctrlCKey); !isQuit(cmd) || *parks != 1 || len(ch) != 0 {
			t.Errorf("quit %v, parks %d, replies %d", isQuit(cmd), *parks, len(ch))
		}
	})
	runBubble(t, "a later call", func(t *testing.T) {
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

func TestParkedPrompt_RepeatedCallID(t *testing.T) {
	result := agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "t1", Content: "ok"}}
	for name, moveOn := range map[string]func(*Model){
		"after the result": func(m *Model) { sendEv(m, "p1", result) },
		"in a new session": func(m *Model) { m.dropOtherSessions("p1") },
	} {
		t.Run(name, func(t *testing.T) {
			m := parkedModel(t)
			m.parkedCallID = "t1"
			m.SetSlashCallbacks(SlashCallbacks{Park: func() { t.Error("parked") }})
			moveOn(m)
			req := bgShellReq
			req.SessionID, req.ToolUseID = "p1", "t1"
			reply := sendReq(m, req)

			if cmd := update(m, ctrlCKey); isQuit(cmd) {
				t.Error("Ctrl+C quit gohome")
			}
			if dec := requireReply(t, reply); dec.Outcome != guard.Deny {
				t.Errorf("outcome = %v, want deny", dec.Outcome)
			}
		})
	}
}
