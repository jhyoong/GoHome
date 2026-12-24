package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

// sendQuestion shows qs as a question call of session sid.
func sendQuestion(m *Model, sid string, qs ...tools.Question) chan QuestionReply {
	ch := make(chan QuestionReply, 1)
	m.Update(QuestionReqMsg{Req: tools.QuestionRequest{SessionID: sid, ToolUseID: "t1", Questions: qs}, Reply: ch})
	return ch
}

func questionReply(t *testing.T, ch chan QuestionReply) QuestionReply {
	t.Helper()
	select {
	case r := <-ch:
		return r
	default:
		t.Fatal("no reply to the question")
		return QuestionReply{}
	}
}

func TestQuestion_SharedQueue(t *testing.T) {
	m := sizedModel(80, 24)
	first := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "cmd-one")})
	question := sendQuestion(m, "main", qDatabase)
	last := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "cmd-two")})

	requireView(t, m, "cmd-one")
	requireView(t, m, "! 2 more prompt(s) queued")
	pressKey(m, qKeys["enter"])
	if dec := <-first; dec.Outcome != guard.AllowOnce {
		t.Errorf("first approval = %+v", dec)
	}

	requireView(t, m, "Which database should the cache use?")
	requireView(t, m, "! 1 more prompt(s) queued")
	requireNoReply(t, last)
	typeRunes(m, "2")
	if r := questionReply(t, question); !reflect.DeepEqual(r.Answers, []tools.Answer{picked("Postgres")}) {
		t.Errorf("answers = %+v", r)
	}

	requireView(t, m, "cmd-two")
	pressKey(m, qKeys["enter"])
	if dec := <-last; dec.Outcome != guard.AllowOnce {
		t.Errorf("last approval = %+v", dec)
	}
}

func TestQuestion_CtrlC(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendQuestion(m, "main", qDatabase)
	pressKey(m, ctrlCKey)
	if r := questionReply(t, ch); !r.Stop {
		t.Errorf("reply = %+v, want Stop", r)
	}
	if m.statusMsg != "Question dismissed" {
		t.Errorf("status = %q", m.statusMsg)
	}
	_, cmd := m.Update(ctrlCKey)
	if cmd == nil {
		t.Fatal("second Ctrl+C does not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("second Ctrl+C does not quit")
	}
}

func TestQuestion_RunCancelled(t *testing.T) {
	m := sizedModel(80, 24)
	active, queued := sendQuestion(m, "main", qDatabase), sendQuestion(m, "main", qTable)
	m.cancelRun()
	if !questionReply(t, active).Stop || !questionReply(t, queued).Stop {
		t.Error("want Stop for the open and the queued question")
	}
	if v := viewText(m); strings.Contains(v, "Esc: stop the run") || strings.Contains(v, "queued") {
		t.Errorf("a prompt is still shown:\n%s", v)
	}
}

func TestQuestion_EditorKept(t *testing.T) {
	m := sizedModel(80, 24)
	now := menuClock(m)
	typeRunes(m, "half a mess")
	*now = now.Add(time.Second)
	ch := sendQuestion(m, "main", qTable)
	if got := m.sessions["main"].activity.Label; got != "Waiting for your answer" {
		t.Errorf("activity = %q", got)
	}
	typeRunes(m, "users")
	m.Update(tea.PasteMsg{Content: "_table"})
	pressKey(m, qKeys["enter"])
	if r := questionReply(t, ch); !reflect.DeepEqual(r.Answers, []tools.Answer{typed("users_table")}) {
		t.Errorf("answers = %+v", r)
	}
	if got := m.sessions["main"].activity.Label; got != "Processing" {
		t.Errorf("activity = %q", got)
	}
	if got := m.editor.Value(); got != "half a mess" {
		t.Errorf("editor = %q", got)
	}
}

// TestPrompt_ShowsOverOverlay checks that a prompt is not hidden by an open
// overlay: its keys work, so the user must see what they answer.
func TestPrompt_ShowsOverOverlay(t *testing.T) {
	overlays := map[string]struct {
		open func(*Model)
		mark string
	}{
		"help":   {(*Model).OpenHelpOverlay, "Ctrl+"},
		"tokens": {(*Model).OpenTokensOverlay, "oken"},
	}
	for name, o := range overlays {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(80, 24)
			o.open(m)
			modal := m.activeModal
			before := viewText(m)

			ch := sendQuestion(m, "main", qDatabase)
			requireView(t, m, "Which database should the cache use?")
			pressKey(m, qKeys["enter"])
			questionReply(t, ch)

			sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls -la")})
			requireView(t, m, "[1] Allow once")
			pressKey(m, qKeys["enter"])

			if m.activeModal != modal || viewText(m) != before {
				t.Errorf("the overlay is not back:\n%s", viewText(m))
			}
		})
	}
}

func TestQuestion_ScrollsChatWhenItFits(t *testing.T) {
	m := sizedModel(80, 24)
	for range 60 {
		m.AddTimelineEntry("main", TimelineEntry{Kind: KindUser, Text: "line"})
	}
	sendQuestion(m, "main", qDatabase)
	m.View()
	pressKey(m, qKeys["pgup"])
	if m.chat.IsAutoScroll() {
		t.Error("PgUp did not scroll the chat")
	}
}

func TestFrontendAskUser(t *testing.T) {
	req := tools.QuestionRequest{SessionID: "main", ToolUseID: "t1", Questions: []tools.Question{qTable}}
	ask := func(reply QuestionReply) ([]tools.Answer, error) {
		spy := msgSpy{got: make(chan tea.Msg, 4)}
		f, _, _ := startSpy(t, spy)
		go func() {
			if msg, ok := (<-spy.got).(QuestionReqMsg); ok {
				msg.Reply <- reply
			}
		}()
		return f.AskUser(context.Background(), req)
	}
	if got, err := ask(QuestionReply{Answers: []tools.Answer{typed("users")}}); err != nil || !reflect.DeepEqual(got, []tools.Answer{typed("users")}) {
		t.Errorf("answers = %+v, err = %v", got, err)
	}
	if _, err := ask(QuestionReply{Stop: true}); !errors.Is(err, tools.ErrStopRun) {
		t.Errorf("err = %v, want ErrStopRun", err)
	}

	if _, err := NewFrontend().AskUser(context.Background(), req); err == nil {
		t.Error("no program wired: want an error")
	}

	// Cancelled before the question: no prompt. Cancelled while it waits:
	// AskUser returns.
	spy := msgSpy{got: make(chan tea.Msg, 4)}
	f, _, _ := startSpy(t, spy)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := f.AskUser(ctx, req)
		done <- err
	}()
	nextMsg(t, spy.got)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("AskUser hangs after a cancel")
	}
	if _, err := f.AskUser(ctx, req); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	select {
	case msg := <-spy.got:
		t.Errorf("message sent after the cancel: %T", msg)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestPrompt_FitsWithPendingMessages checks that messages waiting above an
// open prompt never push its marked row or key line off the screen.
func TestPrompt_FitsWithPendingMessages(t *testing.T) {
	six := tools.Question{Label: "A", Question: strings.Repeat("a long question ", 9)}
	for _, l := range []string{"one", "two", "three", "four", "five", "six"} {
		six.Options = append(six.Options, tools.QuestionOption{Label: l})
	}
	for _, h := range []int{12, 16, 24} {
		for _, queued := range []int{0, 1, 3, 12} {
			setup := func() *Model {
				m := sizedModel(80, h)
				m.sessions["main"].PendingSteer = "a pending message"
				for range queued {
					m.pendingMessages = append(m.pendingMessages, "a queued message")
				}
				m.statusMsg = "a status"
				return m
			}
			check := func(kind string, m *Model, want ...string) {
				t.Helper()
				v := viewText(m)
				if n := strings.Count(v, "\n") + 1; n > h {
					t.Errorf("%s, height %d, %d queued: the frame has %d lines", kind, h, queued, n)
				}
				for _, w := range want {
					if !strings.Contains(v, w) {
						t.Errorf("%s, height %d, %d queued: %q is not shown:\n%s", kind, h, queued, w, v)
					}
				}
			}

			m := setup()
			sendQuestion(m, "main", six)
			for range 5 {
				pressKey(m, qKeys["down"])
			}
			check("question", m, "> [6] six", "Esc: stop the run")

			m = setup()
			sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls")})
			check("approval", m, "> [1] Allow once", "Esc: deny and stop")
		}
	}
}

// A prompt that opens while the user types drops keys for a second, so that a
// key meant for the editor does not answer it (follow-up 76, ADR-033).
func TestPrompt_OpensWhileTyping(t *testing.T) {
	for _, c := range []struct {
		name  string
		input func(m *Model)
		after time.Duration // from the last input to the prompt
		deaf  bool
	}{
		{"typed just before", func(m *Model) { typeRunes(m, "ab") }, time.Second - time.Millisecond, true},
		{"pasted just before", func(m *Model) { m.Update(tea.PasteMsg{Content: "ab"}) }, 0, true},
		{"typed a second before", func(m *Model) { typeRunes(m, "ab") }, time.Second, false},
		{"nothing typed", func(*Model) {}, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := sizedModel(80, 24)
			now := menuClock(m)
			c.input(m)
			*now = now.Add(c.after)
			reply := sendReq(m, bgShellReq)
			m.Update(tuitest.Text("1"))
			if !c.deaf {
				if d := requireReply(t, reply); d.Outcome != guard.AllowOnce {
					t.Errorf("outcome = %v, want allow once", d.Outcome)
				}
				return
			}
			requireNoReply(t, reply)
			if m.statusMsg != promptDeafMsg {
				t.Errorf("status = %q, want the reason", m.statusMsg)
			}
			*now = now.Add(time.Second)
			m.Update(tuitest.Text("1"))
			if d := requireReply(t, reply); d.Outcome != guard.AllowOnce {
				t.Errorf("outcome = %v, want allow once", d.Outcome)
			}
			if m.statusMsg == promptDeafMsg {
				t.Error("the reason is still shown")
			}
		})
	}
}

// A key that answers one prompt does not make the next one wait.
func TestPrompt_AnswerKeyIsNotTyping(t *testing.T) {
	m := sizedModel(80, 24)
	menuClock(m)
	first, second := sendReq(m, bgShellReq), sendReq(m, bgShellReq)
	m.Update(tuitest.Text("1"))
	requireReply(t, first)
	m.Update(tuitest.Text("1"))
	requireReply(t, second)
}

// Esc at a question of a subagent stops only the subagent.
func TestQuestion_SubagentKeyLine(t *testing.T) {
	m := sizedModel(80, 24)
	m.getOrCreateSession("sub-1", 1)
	sendQuestion(m, "sub-1", qDatabase)
	if v := viewText(m); !strings.Contains(v, "Esc: stop the subagent") || strings.Contains(v, "stop the run") {
		t.Errorf("view:\n%s", v)
	}
}

// Esc answers an open prompt, so the spinner must not offer it as a cancel.
func TestPrompt_HidesSpinnerCancelHint(t *testing.T) {
	m := sizedModel(80, 30)
	m.spinner.Start("Working")
	if v := viewText(m); !strings.Contains(v, "Esc Esc to cancel") {
		t.Fatalf("no hint without a prompt:\n%s", v)
	}
	sendReq(m, bgShellReq)
	if v := viewText(m); strings.Contains(v, "Esc Esc to cancel") || !strings.Contains(v, "Waiting for approval") {
		t.Errorf("view:\n%s", v)
	}
}
