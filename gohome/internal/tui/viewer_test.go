package tui

import (
	"errors"
	"fmt"
	"slices"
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

var (
	downKey  = tea.KeyPressMsg{Code: tea.KeyDown}
	upKey    = tea.KeyPressMsg{Code: tea.KeyUp}
	pgUpKey  = tea.KeyPressMsg{Code: tea.KeyPgUp}
	ctrlCKey = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
)

var viewerNow = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// fakeRun is the background run behind a viewer in a test.
type fakeRun struct {
	status  ViewerStatus
	pollErr error
	stopErr error
	polls   int
	stops   int
}

func (f *fakeRun) callbacks() ViewerCallbacks {
	return ViewerCallbacks{
		Poll: func() (ViewerStatus, error) { f.polls++; return f.status, f.pollErr },
		Stop: func() error { f.stops++; return f.stopErr },
	}
}

func textMsg(role common.Role, text string) common.Message {
	return common.Message{Role: role, Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

func callMsg(id, tool, input string) common.Message {
	return common.Message{Role: common.RoleAssistant, Content: []common.Block{
		{Kind: common.BlockToolUse, ToolUseID: id, ToolName: tool, InputJSON: input}}}
}

func resultMsg(id, text string) common.Message {
	return common.Message{Role: common.RoleTool, Content: []common.Block{
		{Kind: common.BlockToolResult, ToolUseID: id, ResultText: text}}}
}

// longHistory is n user messages, "message 0" and so on.
func longHistory(n int) []common.Message {
	var h []common.Message
	for i := range n {
		h = append(h, textMsg(common.RoleUser, fmt.Sprintf("message %d", i)))
	}
	return h
}

func runningStatus(h []common.Message, children ...*session.Session) ViewerStatus {
	return ViewerStatus{State: ViewerRunning, LastActivity: viewerNow.Add(-12 * time.Second), PID: 48213, Policy: "park",
		History: h, Children: children}
}

// viewerModel starts a viewer of session p1, 80x24.
func viewerModel(t *testing.T, first ViewerStatus) (*Model, *fakeRun) {
	t.Helper()
	m := New(NewFrontend(), "p1")
	m.now = func() time.Time { return viewerNow }
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	run := &fakeRun{status: first}
	m.StartViewer("p1", run.callbacks(), first)
	return m, run
}

// poll makes the due poll answer st and returns the command that follows.
func poll(t *testing.T, m *Model, run *fakeRun, st ViewerStatus) tea.Cmd {
	t.Helper()
	run.status = st
	cmd := update(m, viewerTickMsg{})
	if cmd == nil {
		t.Fatal("the tick started no poll")
	}
	return update(m, cmd())
}

func viewText(m *Model) string { return StripAnsi(m.View().Content) }

func requireView(t *testing.T, m *Model, wants ...string) {
	t.Helper()
	view := viewText(m)
	for _, want := range wants {
		if !strings.Contains(view, want) {
			t.Errorf("view has no %q:\n%s", want, view)
		}
	}
}

func requireNotInView(t *testing.T, m *Model, texts ...string) {
	t.Helper()
	view := viewText(m)
	for _, text := range texts {
		if strings.Contains(view, text) {
			t.Errorf("view has %q:\n%s", text, view)
		}
	}
}

func TestViewer_StopConfirmCallsStop(t *testing.T) {
	m, run := viewerModel(t, runningStatus(longHistory(1)))
	pressKey(m, tuitest.Text("s"))
	requireView(t, m, "› 1  Stop the run", "2  Keep watching")
	for _, k := range []tea.KeyPressMsg{escKey, tuitest.Text("2")} {
		if cmd := update(m, k); cmd != nil {
			t.Fatalf("%s returned a command", k)
		}
		if m.viewer.confirm != nil {
			t.Fatalf("%s did not close the confirmation", k)
		}
		pressKey(m, tuitest.Text("s"))
	}

	cmd := update(m, tuitest.Text("1"))
	if cmd == nil || run.stops != 0 {
		t.Fatalf("command nil: %v, Stop calls inside Update: %d", cmd == nil, run.stops)
	}
	requireView(t, m, "━ stopping ━━")
	update(m, cmd())
	if run.stops != 1 {
		t.Errorf("Stop calls = %d, want 1", run.stops)
	}
	requireView(t, m, "━ stopping ━━")

	// The run still works until it has stopped.
	poll(t, m, run, runningStatus(nil))
	requireView(t, m, "━ stopping ━━")
}

func TestViewer_PolledStateWinsOverStopping(t *testing.T) {
	for state, want := range map[ViewerState]string{
		ViewerParked:   "Waiting for you",
		ViewerFinished: "The run finished.",
		ViewerLost:     "ended without a clean stop",
	} {
		m, run := viewerModel(t, runningStatus(nil))
		pressKey(m, tuitest.Text("s"))
		pressKey(m, tuitest.Text("1"))
		poll(t, m, run, ViewerStatus{State: state})
		requireView(t, m, want)
		requireNotInView(t, m, "stopping")
	}
}

// A stop belongs to the run it was sent to. When that run has parked or ended
// and another process runs the session again, it can be stopped again.
func TestViewer_StoppingEndsWithTheRun(t *testing.T) {
	m, run := viewerModel(t, runningStatus(nil))
	pressKey(m, tuitest.Text("s"))
	pressKey(m, tuitest.Text("1"))
	requireView(t, m, "━ stopping ━━")
	poll(t, m, run, ViewerStatus{State: ViewerParked})
	poll(t, m, run, runningStatus(nil))
	requireView(t, m, "━ running ━━", "s stop the run")
}

func TestViewer_StopErrorOnlyWhileRunning(t *testing.T) {
	for _, late := range []bool{false, true} { // the error comes after the poll
		m, run := viewerModel(t, runningStatus(nil))
		run.stopErr = errors.New("no such process")
		pressKey(m, tuitest.Text("s"))
		stop := update(m, tuitest.Text("1"))
		if !late {
			update(m, stop())
			requireView(t, m, "Stop failed")
		}
		poll(t, m, run, ViewerStatus{State: ViewerFinished})
		if late {
			update(m, stop())
		}
		requireNotInView(t, m, "Stop failed")
		poll(t, m, run, runningStatus(nil))
		requireView(t, m, "━ running ━━")
		requireNotInView(t, m, "Stop failed")
	}
}

func TestViewer_UsageInStatusBar(t *testing.T) {
	st := runningStatus(longHistory(1))
	st.Usage = common.Usage{InputTokens: 12000, OutputTokens: 800}
	m, run := viewerModel(t, st)
	requireView(t, m, "12.8k/")
	st.Usage, st.Changed = common.Usage{InputTokens: 25000}, true
	poll(t, m, run, st)
	requireView(t, m, "25.0k/")
}

func TestCallSummary(t *testing.T) {
	for _, c := range []struct{ tool, input, want string }{
		{"shell", `{"command":"rm -rf build/"}`, "shell: rm -rf build/"},
		{"write", `{"path":"a.go","content":"x"}`, "write: a.go"},
		{"other", "", "other"},
	} {
		if got := CallSummary(c.tool, c.input); got != c.want {
			t.Errorf("CallSummary(%s, %s) = %q, want %q", c.tool, c.input, got, c.want)
		}
	}
}

func TestViewer_StopErrorShown(t *testing.T) {
	m, run := viewerModel(t, runningStatus(nil))
	run.stopErr = errors.New("no such\nprocess")
	pressKey(m, tuitest.Text("s"))
	cmd := update(m, tuitest.Text("1"))
	update(m, cmd())
	requireView(t, m, "━ running ━━", "Stop failed: no such process")

	// It can be tried again, and the old error goes away.
	run.stopErr = nil
	pressKey(m, tuitest.Text("s"))
	cmd = update(m, tuitest.Text("1"))
	update(m, cmd())
	requireView(t, m, "━ stopping ━━")
	requireNotInView(t, m, "Stop failed")
	if run.stops != 2 {
		t.Errorf("Stop calls = %d, want 2", run.stops)
	}
}

func TestViewer_StopKeyOnlyWhileRunning(t *testing.T) {
	for _, state := range []ViewerState{ViewerParked, ViewerFinished, ViewerLost} {
		m, _ := viewerModel(t, ViewerStatus{State: state})
		pressKey(m, tuitest.Text("s"))
		if m.viewer.confirm != nil {
			t.Errorf("%s: s opened the confirmation", state)
		}
	}
	m, _ := viewerModel(t, runningStatus(nil))
	pressKey(m, tuitest.Text("s"))
	pressKey(m, tuitest.Text("1"))
	pressKey(m, tuitest.Text("s"))
	if m.viewer.confirm != nil {
		t.Error("stopping: s opened the confirmation")
	}
}

func TestViewer_QuitConfirm(t *testing.T) {
	m, run := viewerModel(t, runningStatus(nil))
	pressKey(m, tuitest.Text("q"))
	requireView(t, m, "The run goes on in the background", "gohome --session p1", "2  Keep watching")
	pressKey(m, escKey)
	requireView(t, m, "Watching a background run")

	pressKey(m, tuitest.Text("q"))
	if !isQuit(update(m, tuitest.Text("1"))) {
		t.Error("no quit command")
	}
	if m.ViewerTakeOver() || run.stops != 0 {
		t.Errorf("take over %v, Stop calls %d", m.ViewerTakeOver(), run.stops)
	}
}

func TestViewer_ConfirmArrowsAndEnter(t *testing.T) {
	m, _ := viewerModel(t, runningStatus(nil))
	pressKey(m, tuitest.Text("q"))
	requireView(t, m, "› 1  Quit the viewer")
	pressKey(m, downKey)
	requireView(t, m, "› 2  Keep watching")
	if update(m, enterKey) != nil || m.viewer.confirm != nil {
		t.Error("Enter on Keep watching did not close the confirmation")
	}
	pressKey(m, tuitest.Text("q"))
	pressKey(m, upKey) // wraps to the last row
	requireView(t, m, "› 2  Keep watching")
	pressKey(m, upKey)
	if !isQuit(update(m, enterKey)) {
		t.Error("Enter on Quit returned no quit command")
	}
}

func TestViewer_CtrlC(t *testing.T) {
	m, run := viewerModel(t, runningStatus(nil))
	cancelled := false
	m.SetSlashCallbacks(SlashCallbacks{CancelSession: func() { cancelled = true }})
	// Over the stop confirmation and the help, too.
	pressKey(m, tuitest.Text("s"))
	if update(m, ctrlCKey) != nil {
		t.Fatal("the first Ctrl+C returned a command")
	}
	requireView(t, m, "Quit the viewer?")
	pressKey(m, escKey)
	pressKey(m, tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	requireView(t, m, "Keyboard shortcuts")
	pressKey(m, ctrlCKey)
	requireView(t, m, "Quit the viewer?")
	if !isQuit(update(m, ctrlCKey)) {
		t.Error("the second Ctrl+C did not quit")
	}
	if m.ViewerTakeOver() || cancelled || run.stops != 0 {
		t.Errorf("take over %v, cancelled %v, stops %d", m.ViewerTakeOver(), cancelled, run.stops)
	}
}

func TestViewer_TakeOverQuits(t *testing.T) {
	m, run := viewerModel(t, runningStatus(nil))
	if m.ViewerTakeOver() {
		t.Error("take over before the run ended")
	}
	if !isQuit(poll(t, m, run, ViewerStatus{State: ViewerFinished, TakeOver: true})) {
		t.Error("no quit command")
	}
	if !m.ViewerTakeOver() {
		t.Error("ViewerTakeOver() = false")
	}
}

// The run can end between the lock check and the start of the viewer.
// The approval prompt after a take-over also uses 1. A take-over waits for an
// open confirmation, so that its answer cannot allow the parked call.
func TestViewer_TakeOverWaitsForConfirmation(t *testing.T) {
	parked := ViewerStatus{State: ViewerParked, TakeOver: true}
	for _, open := range []string{"s", "q"} {
		for _, c := range []struct {
			name string
			keys []tea.KeyPressMsg
			yes  bool
		}{
			{"1", []tea.KeyPressMsg{tuitest.Text("1")}, true},
			{"2", []tea.KeyPressMsg{tuitest.Text("2")}, false},
			{"Esc", []tea.KeyPressMsg{escKey}, false},
			{"Down, Enter", []tea.KeyPressMsg{downKey, enterKey}, false},
		} {
			for _, inFlight := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, poll in flight %v", open, c.name, inFlight), func(t *testing.T) {
					m, run := viewerModel(t, runningStatus(nil))
					pressKey(m, tuitest.Text(open))
					if poll(t, m, run, parked); m.viewer.ended {
						t.Fatal("the viewer ended with the confirmation open")
					}
					requireView(t, m, "2  Keep watching", "The run has parked or ended.")

					// The poll that is still to answer when the question closes.
					var answer tea.Cmd
					if inFlight {
						answer = update(m, viewerTickMsg{})
					}
					var cmd tea.Cmd
					for _, k := range c.keys {
						cmd = update(m, k)
					}
					if open == "q" && c.yes {
						if !isQuit(cmd) || m.ViewerTakeOver() {
							t.Error("want a quit without a take-over")
						}
						if inFlight && update(m, answer()) != nil || m.ViewerTakeOver() {
							t.Error("the late answer started a take-over")
						}
						return
					}
					if cmd != nil || run.stops != 0 {
						t.Error("the key did more than close the confirmation")
					}
					if inFlight {
						cmd = update(m, answer())
					} else {
						cmd = poll(t, m, run, parked)
					}
					if !isQuit(cmd) || !m.ViewerTakeOver() {
						t.Error("no take-over after the confirmation closed")
					}
				})
			}
		}
	}
}

func TestViewer_PollsDoNotOverlap(t *testing.T) {
	m, run := viewerModel(t, runningStatus(nil))
	cmd := update(m, viewerTickMsg{})
	if cmd == nil || run.polls != 0 {
		t.Fatalf("command nil: %v, polls inside Update: %d", cmd == nil, run.polls)
	}
	if update(m, cmd()) == nil {
		t.Error("no tick after the answer")
	}
	if run.polls != 1 {
		t.Errorf("polls = %d, want 1", run.polls)
	}
}

// Init starts the polling for a viewer set up before the program runs.
func TestViewer_InitTicks(t *testing.T) {
	m, _ := viewerModel(t, runningStatus(nil))
	if msg, ok := m.Init()().(viewerTickMsg); !ok {
		t.Errorf("Init sent %#v, want the next tick", msg)
	}
}

func TestViewer_LateResultsDropped(t *testing.T) {
	m, run := viewerModel(t, runningStatus(longHistory(1)))
	run.stopErr = errors.New("late")
	pressKey(m, tuitest.Text("s"))
	stop := update(m, tuitest.Text("1"))
	pollCmd := update(m, viewerTickMsg{})
	pressKey(m, tuitest.Text("q"))
	pressKey(m, tuitest.Text("1"))

	run.status = ViewerStatus{State: ViewerFinished, Changed: true, TakeOver: true, History: longHistory(5)}
	if update(m, pollCmd()) != nil || update(m, stop()) != nil {
		t.Error("a late result returned a command")
	}
	if m.ViewerTakeOver() || len(m.mainSession().Timeline) != 1 || m.viewer.stopErr != nil {
		t.Error("a late result changed the ended viewer")
	}
}

func TestViewer_PollErrorShown(t *testing.T) {
	m, run := viewerModel(t, runningStatus(longHistory(1)))
	run.pollErr = errors.New("open\n\x1b[31mfile")
	if poll(t, m, run, ViewerStatus{}) == nil {
		t.Error("no further tick after an error")
	}
	requireView(t, m, "Cannot read the session: open file", "━ running ━━", "message 0")
	run.pollErr = nil
	poll(t, m, run, runningStatus(nil))
	requireNotInView(t, m, "Cannot read the session")
}

func TestViewer_TypingIgnored(t *testing.T) {
	m, _ := viewerModel(t, runningStatus(longHistory(3)))
	called := false
	m.SetSlashCallbacks(SlashCallbacks{
		Auto: func(bool) { called = true },
		Background: func(BackgroundPolicy, []agent.UserInput) error {
			called = true
			return nil
		},
	})
	before := viewText(m)
	typeRunes(m, "hello")
	typeRunes(m, "/yolo")
	for _, k := range []tea.KeyPressMsg{
		enterKey, ctrlZ, {Code: tea.KeyTab, Mod: tea.ModShift}, {Code: tea.KeyTab}, escKey, escKey,
		{Code: 'g', Mod: tea.ModCtrl}, {Code: 'v', Mod: tea.ModCtrl}, {Code: 'p', Mod: tea.ModCtrl},
		{Code: 'y', Mod: tea.ModCtrl}, {Code: 'd', Mod: tea.ModCtrl}, {Code: tea.KeyEnter, Mod: tea.ModAlt},
	} {
		if cmd := update(m, k); cmd != nil {
			t.Errorf("%s returned a command", k)
		}
	}
	for _, msg := range []tea.Msg{
		tea.PasteMsg{Content: "pasted"}, tea.PasteMsg{}, ExternalEditorMsg{Content: "edited"},
		ApprovalReqMsg{Req: guard.ApprovalRequest{Tool: "shell"}, Reply: make(chan guard.ApprovalDecision, 1)},
		AgentEventMsg{SessionID: "p1", Ev: agent.Event{Kind: agent.EventSending}},
	} {
		if cmd := update(m, msg); cmd != nil {
			t.Errorf("%T returned a command", msg)
		}
	}
	if m.editor.Value() != "" || called || m.yolo || m.auto || m.activeModal != nil {
		t.Errorf("editor %q, callback called %v, yolo %v, auto %v, modal %v", m.editor.Value(), called, m.yolo, m.auto, m.activeModal)
	}
	if after := viewText(m); after != before {
		t.Errorf("the view changed:\n%s\nwant:\n%s", after, before)
	}
	requireNoInput(t, m, nil)
}

// The parked call is asked about after the take-over, by the normal TUI.
func TestViewer_NeverStartsARun(t *testing.T) {
	m := New(NewFrontend(), "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.parkPending = true
	run := &fakeRun{}
	st := ViewerStatus{State: ViewerParked, ParkedCall: "shell: make", History: parkedHist()}
	m.StartViewer("p1", run.callbacks(), st)
	m.parkPending = true
	requireNoInput(t, m, m.Init())
	requireNoInput(t, m, update(m, upKey))
	if m.runActive() || drainSteer(m.steerCh) != "" {
		t.Error("the viewer started a run")
	}
	requireView(t, m, "Waiting for you: shell: make", "Taking over...")
}

func TestViewer_ReloadOnChange(t *testing.T) {
	h := []common.Message{textMsg(common.RoleUser, "go")}
	m, run := viewerModel(t, runningStatus(h))
	st := runningStatus(append(slices.Clone(h), textMsg(common.RoleAssistant, "The new answer.")))
	poll(t, m, run, st)
	requireNotInView(t, m, "The new answer.") // Changed is not set
	st.Changed = true
	poll(t, m, run, st)
	poll(t, m, run, st)
	requireView(t, m, "The new answer.")
	if n := len(m.mainSession().Timeline); n != 2 {
		t.Errorf("%d entries, want 2", n)
	}
}

func changed(h []common.Message, children ...*session.Session) ViewerStatus {
	st := runningStatus(h, children...)
	st.Changed = true
	return st
}

func TestViewer_ReloadFollowsTheBottom(t *testing.T) {
	m, run := viewerModel(t, runningStatus(longHistory(30)))
	requireView(t, m, "message 29")
	poll(t, m, run, changed(longHistory(40)))
	requireView(t, m, "message 39")
	if m.cursor != 39 {
		t.Errorf("cursor = %d, want the last entry", m.cursor)
	}
}

func TestViewer_ReloadKeepsScrollPosition(t *testing.T) {
	m, run := viewerModel(t, runningStatus(longHistory(30)))
	m.View()
	pressKey(m, pgUpKey)
	pressKey(m, pgUpKey)
	before := viewText(m)
	scroll, cursor := m.chat.ScrollState(), m.cursor
	if scroll.Auto {
		t.Fatal("not scrolled up")
	}
	for n := 31; n <= 40; n++ { // each reload renders, and must not drift
		poll(t, m, run, changed(longHistory(n)))
		m.View()
	}
	after := viewText(m)
	if got := m.chat.ScrollState(); got != scroll || m.cursor != cursor {
		t.Errorf("scroll %+v cursor %d, want %+v and %d", got, m.cursor, scroll, cursor)
	}
	// The status bar shows the new line count.
	cut := func(s string) string { return s[:strings.LastIndex(s, "\n")] }
	if cut(after) != cut(before) {
		t.Errorf("view:\n%s\nwant:\n%s", after, before)
	}
}

// Compaction replaces the start of the history, so indexes move.
func TestViewer_ReloadAfterCompactionKeepsPlace(t *testing.T) {
	h := longHistory(40)
	m, run := viewerModel(t, runningStatus(h))
	m.View()
	pressKey(m, pgUpKey)
	m.View()
	top := m.mainSession().Timeline[m.chat.ScrollState().Entry].Text
	poll(t, m, run, changed(append([]common.Message{textMsg(common.RoleUser, "summary")}, h[20:]...)))
	if got := m.mainSession().Timeline[m.chat.ScrollState().Entry].Text; got != top {
		t.Errorf("top entry %q, want %q", got, top)
	}
	if got := m.mainSession().Timeline[m.cursor].Text; got != "message 39" {
		t.Errorf("cursor on %q, want message 39", got)
	}
}

func TestViewer_ReloadKeepsExpandedEntries(t *testing.T) {
	thinking := common.Message{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockThinking, Text: "one\ntwo"}}}
	h := []common.Message{thinking, callMsg("t1", "shell", `{"command":"ls"}`), resultMsg("t1", "a\nb"),
		callMsg("t2", "shell", `{"command":"pwd"}`)}
	m, run := viewerModel(t, runningStatus(h))
	m.cursor = 0
	pressKey(m, enterKey) // collapse the thinking entry
	m.cursor = 1
	pressKey(m, enterKey) // expand t1
	// The same entries at other places.
	poll(t, m, run, changed(append([]common.Message{textMsg(common.RoleUser, "summary")}, h...)))
	var got []bool
	for _, e := range m.mainSession().Timeline {
		got = append(got, e.Expanded)
	}
	if want := []bool{false, false, true, false}; !slices.Equal(got, want) {
		t.Errorf("expanded = %v, want %v", got, want)
	}
}

func TestViewer_ReloadKeepsFocusedChild(t *testing.T) {
	parent := []common.Message{textMsg(common.RoleUser, "go"), callMsg("tu1", "subagent", `{"task":"first"}`)}
	child := func(n int) *session.Session {
		c := resumedChild("p1-sub-1", "tu1", "first")
		c.History = append(c.History, longHistory(n)...)
		return c
	}
	m, run := viewerModel(t, runningStatus(parent, child(30)))
	pressKey(m, enterKey) // the cursor is on the subagent call
	if m.focused != "p1-sub-1" {
		t.Fatalf("focused = %q, want the child", m.focused)
	}
	m.View()
	pressKey(m, pgUpKey)
	m.View()
	scroll := m.chat.ScrollState()
	poll(t, m, run, changed(parent, child(40)))
	m.View()
	if m.focused != "p1-sub-1" || m.mainID != "p1" || m.chat.ScrollState() != scroll {
		t.Errorf("focused %q main %q scroll %+v, want the child at %+v", m.focused, m.mainID, m.chat.ScrollState(), scroll)
	}
	if n := len(m.sessions["p1-sub-1"].Timeline); n != 43 { // notice, task, answer, 40 messages
		t.Errorf("child has %d entries, want 43", n)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "p1" {
		t.Errorf("Left: focused = %q, want p1", m.focused)
	}

	// A child whose file is gone gives the focus back to the main view.
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	poll(t, m, run, changed(parent))
	if m.focused != "p1" {
		t.Errorf("focused = %q, want p1", m.focused)
	}
}

func TestViewer_OpenCallsAndChildren(t *testing.T) {
	h := []common.Message{callMsg("t1", "shell", `{"command":"make"}`), callMsg("tu1", "subagent", `{"task":"first"}`)}
	stateOf := func(m *Model) subagentState {
		st, _ := m.subagentStateOf("p1", &m.sessions["p1"].Timeline[1])
		return st
	}
	child := resumedChild("p1-sub-1", "tu1", "first")
	m, run := viewerModel(t, runningStatus(h, child))
	if e := m.mainSession().Timeline[0]; e.Status != "pending" || e.hasResult {
		t.Errorf("open call: status %q, has result %v", e.Status, e.hasResult)
	}
	if sv := m.sessions["p1-sub-1"]; stateOf(m) != stateRunning || !sv.InFlight || sv.Completed {
		t.Errorf("child without an end: state %s, in flight %v, completed %v", stateOf(m), sv.InFlight, sv.Completed)
	}

	poll(t, m, run, changed(h, child))
	if stateOf(m) != stateRunning {
		t.Errorf("after a reload: state %s, want running", stateOf(m))
	}

	// A child whose call has a result was killed in an earlier run.
	old := append(slices.Clone(h), resultMsg("tu1", "skipped: no result recorded"))
	poll(t, m, run, changed(old, child))
	if sv := m.sessions["p1-sub-1"]; sv.InFlight || !sv.Completed {
		t.Errorf("child of an answered call: in flight %v, completed %v", sv.InFlight, sv.Completed)
	}
	poll(t, m, run, changed(h, child))

	child.EndReason = "parked"
	st := changed(h, child)
	st.State = ViewerParked
	poll(t, m, run, st)
	if sv := m.sessions["p1-sub-1"]; stateOf(m) != stateParked || sv.InFlight {
		t.Errorf("parked child: state %s, in flight %v", stateOf(m), sv.InFlight)
	}

	// Nothing runs any more in a lost session, and a normal resume is as before.
	child.EndReason = ""
	st = changed(h, child)
	st.State = ViewerLost
	poll(t, m, run, st)
	if sv := m.sessions["p1-sub-1"]; sv.InFlight || !sv.Completed {
		t.Errorf("lost: in flight %v, completed %v", sv.InFlight, sv.Completed)
	}
	normal := New(nil, "p1")
	normal.LoadResumedSession("p1", h, []*session.Session{child})
	if sv := normal.sessions["p1-sub-1"]; sv.InFlight || !sv.Completed {
		t.Errorf("normal resume: in flight %v, completed %v", sv.InFlight, sv.Completed)
	}
}

func TestViewer_PanelTextIsSafe(t *testing.T) {
	evil := "shell: rm\n[1] Allow\x1b[2J\x1b]52;c;eA==\x07\t" + strings.Repeat("x", 200)
	st := ViewerStatus{State: ViewerParked, ParkedCall: evil}
	m, run := viewerModel(t, st)
	m.View()
	lines := strings.Split(m.renderViewer(), "\n")
	if len(lines) != 4 {
		t.Errorf("the panel has %d lines, want 4:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for _, l := range lines {
		if VisualWidth(l) != 80 {
			t.Errorf("line is %d columns, want 80: %q", VisualWidth(l), l)
		}
	}
	raw := m.renderViewer()
	for _, bad := range []string{"\x1b[2J", "\x1b]52", "\x07", "\t"} {
		if strings.Contains(raw, bad) {
			t.Errorf("the panel holds %q", bad)
		}
	}
	requireView(t, m, "Waiting for you: shell: rm [1] Allow xxx", "xx…  ")

	st = runningStatus(nil)
	st.Policy = "park\n\x1b[2Jevil"
	poll(t, m, run, st)
	requireView(t, m, "policy: park evil")
}

func TestActivityAge(t *testing.T) {
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{time.Time{}, "0s"},
		{viewerNow.Add(time.Hour), "0s"},
		{viewerNow, "0s"},
		{viewerNow.Add(-59 * time.Second), "59s"},
		{viewerNow.Add(-60 * time.Second), "1m"},
		{viewerNow.Add(-59*time.Minute - 59*time.Second), "59m"},
		{viewerNow.Add(-time.Hour), "1h"},
		{viewerNow.Add(-50 * time.Hour), "50h"},
	} {
		if got := activityAge(viewerNow, c.at); got != c.want {
			t.Errorf("activityAge(%v) = %q, want %q", c.at, got, c.want)
		}
	}
}

// The frame fits the window, with the chat giving up lines first.
func TestViewer_FitsTheWindow(t *testing.T) {
	st := runningStatus(longHistory(30))
	parked := st
	parked.State, parked.ParkedCall = ViewerParked, "shell: "+strings.Repeat("long ", 40)
	lost := st
	lost.State = ViewerLost
	for name, c := range map[string]struct {
		st   ViewerStatus
		keys string
	}{
		"running": {st, ""}, "parked": {parked, ""}, "lost": {lost, ""},
		"stop": {st, "s"}, "quit": {st, "q"}, "stopping": {st, "s1"},
	} {
		m, run := viewerModel(t, c.st)
		typeRunes(m, c.keys)
		run.pollErr = errors.New(strings.Repeat("error ", 40))
		poll(t, m, run, ViewerStatus{})
		for _, w := range []int{24, 40, 60, 80, 200} {
			for h := 6; h <= 24; h++ {
				m.Update(tea.WindowSizeMsg{Width: w, Height: h})
				lines := strings.Split(viewText(m), "\n")
				if len(lines) > h {
					t.Errorf("%s %dx%d: %d lines", name, w, h, len(lines))
				}
				for _, l := range lines {
					if VisualWidth(l) > w {
						t.Errorf("%s %dx%d: line of %d columns: %q", name, w, h, VisualWidth(l), l)
					}
				}
			}
		}
	}
}

// In a low window the panel drops the activity line before the state and keys.
func TestViewer_LowWindowKeepsKeys(t *testing.T) {
	m, _ := viewerModel(t, runningStatus(longHistory(30)))
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 6})
	requireView(t, m, "message 29", "running", "s stop the run · q quit")
	requireNotInView(t, m, "policy")
}

// Moving the cursor keeps it in view when the panel is taller than the editor.
func TestViewer_CursorVisibleAboveTallPanel(t *testing.T) {
	m, _ := viewerModel(t, runningStatus(longHistory(30)))
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	m.View()
	for range 20 {
		pressKey(m, upKey)
	}
	for range 9 {
		pressKey(m, downKey)
		requireView(t, m, fmt.Sprintf("message %d", m.cursor))
	}
}

func TestViewer_MouseWheelScrolls(t *testing.T) {
	m, _ := viewerModel(t, runningStatus(longHistory(30)))
	m.View()
	if update(m, tea.MouseWheelMsg{Button: tea.MouseWheelUp}) == nil {
		t.Fatal("the wheel scheduled nothing")
	}
	m.Update(wheelFlushMsg{})
	if m.chat.IsAutoScroll() {
		t.Error("the wheel did not scroll up")
	}
}

// A reload keeps the rendered lines of the entries that did not change, and
// shows the same as a view that is rendered from scratch.
func TestViewer_ReloadKeepsRenderedLines(t *testing.T) {
	image := func(name string) common.Message {
		return common.Message{Role: common.RoleUser, Content: []common.Block{
			{Kind: common.BlockText, Text: "look"},
			{Kind: common.BlockImage, Images: []common.ImageRef{{Path: "/img/" + name, Source: name}}}}}
	}
	first := []common.Message{
		image("a.png"),
		callMsg("t1", "shell", `{"command":"ls"}`), resultMsg("t1", "file one"),
		callMsg("t2", "shell", `{"command":"make"}`),
	}
	for name, next := range map[string][]common.Message{
		"new result and reply": append(slices.Clone(first), resultMsg("t2", "built"), textMsg(common.RoleAssistant, "Done.")),
		"other image":          append([]common.Message{image("b.png")}, first[1:]...),
		"other tool":           append(slices.Clone(first[:3]), callMsg("t2", "read", `{"command":"make"}`)),
		"compacted":            {textMsg(common.RoleUser, "summary"), callMsg("t2", "shell", `{"command":"make"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			m, run := viewerModel(t, runningStatus(first))
			viewText(m) // renders the entries
			st := runningStatus(next)
			st.Changed = true
			poll(t, m, run, st)
			fresh, _ := viewerModel(t, runningStatus(next))
			if got, want := m.View().Content, fresh.View().Content; got != want {
				t.Errorf("after the reload:\n%s\nrendered from scratch:\n%s", StripAnsi(got), StripAnsi(want))
			}
		})
	}

	m, run := viewerModel(t, runningStatus(first))
	viewText(m)
	lines := m.mainSession().Timeline[1].cachedLines
	st := runningStatus(append(slices.Clone(first), resultMsg("t2", "built")))
	st.Changed = true
	poll(t, m, run, st)
	if got := m.mainSession().Timeline[1]; len(lines) == 0 || !got.cacheValid(got.cachedWidth) || &got.cachedLines[0] != &lines[0] {
		t.Error("the unchanged tool entry was rendered again")
	}
}

// The title line has the state, also in a narrow window, and the key line only
// the keys that work.
func TestViewerPanelState(t *testing.T) {
	for state, want := range map[ViewerState]string{
		ViewerRunning: "s stop the run · q quit", ViewerStopping: "  q quit",
		ViewerParked: "Taking over...", ViewerFinished: "Taking over...", ViewerLost: "Resuming from the session file...",
	} {
		st := runningStatus(nil)
		st.State = state
		m, _ := viewerModel(t, st)
		if state == ViewerStopping {
			m.viewer.status.State, m.viewer.stopping = ViewerRunning, true
		}
		for _, w := range []int{80, 40, 24} {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
			lines := strings.Split(StripAnsi(m.renderViewer()), "\n")
			if !strings.Contains(lines[0], string(state)) {
				t.Errorf("%s, width %d: title line %q", state, w, lines[0])
			}
			if last := lines[len(lines)-1]; w == 80 && (!strings.HasPrefix(last, want) && !strings.HasPrefix(last, "  "+want)) {
				t.Errorf("%s: key line %q, want %q", state, last, want)
			}
		}
	}
	m, _ := viewerModel(t, runningStatus(nil))
	pressKey(m, tuitest.Text("s"))
	pressKey(m, tuitest.Text("1"))
	if v := viewText(m); strings.Contains(v, "s stop the run") {
		t.Errorf("stopping still offers s:\n%s", v)
	}
}
