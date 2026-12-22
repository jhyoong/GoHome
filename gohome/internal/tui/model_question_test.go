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
)

var ctrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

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

func viewText(m *Model) string { return StripAnsi(m.View().Content) }

func wantInView(t *testing.T, m *Model, want string) {
	t.Helper()
	if v := viewText(m); !strings.Contains(v, want) {
		t.Fatalf("view does not contain %q:\n%s", want, v)
	}
}

func TestQuestion_SharedQueue(t *testing.T) {
	m := sizedModel(80, 24)
	first := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "cmd-one")})
	question := sendQuestion(m, "main", qDatabase)
	last := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "cmd-two")})

	wantInView(t, m, "cmd-one")
	wantInView(t, m, "! 2 more prompt(s) queued")
	pressKey(m, qKeys["enter"])
	if dec := <-first; dec.Outcome != guard.AllowOnce {
		t.Errorf("first approval = %+v", dec)
	}

	wantInView(t, m, "Which database should the cache use?")
	wantInView(t, m, "! 1 more prompt(s) queued")
	requireNoReply(t, last)
	typeRunes(m, "2")
	if r := questionReply(t, question); !reflect.DeepEqual(r.Answers, []tools.Answer{picked("Postgres")}) {
		t.Errorf("answers = %+v", r)
	}

	wantInView(t, m, "cmd-two")
	pressKey(m, qKeys["enter"])
	if dec := <-last; dec.Outcome != guard.AllowOnce {
		t.Errorf("last approval = %+v", dec)
	}
}

func TestQuestion_CtrlC(t *testing.T) {
	m := sizedModel(80, 24)
	ch := sendQuestion(m, "main", qDatabase)
	pressKey(m, ctrlC)
	if r := questionReply(t, ch); !r.Stop {
		t.Errorf("reply = %+v, want Stop", r)
	}
	if m.statusMsg != "Question dismissed" {
		t.Errorf("status = %q", m.statusMsg)
	}
	_, cmd := m.Update(ctrlC)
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
	typeRunes(m, "half a mess")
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
			wantInView(t, m, "Which database should the cache use?")
			pressKey(m, qKeys["enter"])
			questionReply(t, ch)

			sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls -la")})
			wantInView(t, m, "[1] Allow once")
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
