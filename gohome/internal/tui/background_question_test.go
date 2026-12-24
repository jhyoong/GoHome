package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var bgQuestionReq = tools.QuestionRequest{SessionID: "main", ToolUseID: "q1", Questions: []tools.Question{qTable}}

func TestFrontend_DetachDecidesQuestions(t *testing.T) {
	ask := map[string]func(t *testing.T, p BackgroundPolicy) (*Frontend, []tools.Answer, error){
		"asked after the detach": func(_ *testing.T, p BackgroundPolicy) (*Frontend, []tools.Answer, error) {
			f := detached(p, "")
			ans, err := f.AskUser(context.Background(), bgQuestionReq)
			return f, ans, err
		},
		"open at the detach": func(t *testing.T, p BackgroundPolicy) (*Frontend, []tools.Answer, error) {
			spy := msgSpy{got: make(chan tea.Msg, 8)}
			f, _, _ := startSpy(t, spy)
			var ans []tools.Answer
			errc := make(chan error, 1)
			go func() {
				var err error
				ans, err = f.AskUser(context.Background(), bgQuestionReq)
				errc <- err
			}()
			if msg, ok := nextMsg(t, spy.got).(QuestionReqMsg); !ok {
				t.Fatalf("got %T, want QuestionReqMsg", msg)
			}
			f.Detach(p, nil, "")
			select {
			case err := <-errc:
				return f, ans, err
			case <-time.After(time.Second):
				t.Fatal("AskUser still blocked 1 s after Detach")
				return nil, nil, nil
			}
		},
	}
	for name, ask := range ask {
		for _, p := range []BackgroundPolicy{BackgroundPark, BackgroundDeny, BackgroundAuto, BackgroundYolo} {
			t.Run(name+", "+string(p), func(t *testing.T) {
				f, ans, err := ask(t, p)
				if p == BackgroundPark {
					if !errors.Is(err, tools.ErrParked) || !f.bg.parked {
						t.Errorf("err = %v, parked %v; want it parked", err, f.bg.parked)
					}
					return
				}
				if err != nil || len(ans) != 0 || f.bg.parked {
					t.Errorf("answers = %+v, err = %v, parked %v; want no answer", ans, err, f.bg.parked)
				}
			})
		}
	}
}

func TestFrontend_DetachQuestionCancelled(t *testing.T) {
	f := detached(BackgroundPark, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.AskUser(ctx, bgQuestionReq); !errors.Is(err, context.Canceled) || f.bg.parked {
		t.Errorf("err = %v, parked %v; want context.Canceled", err, f.bg.parked)
	}
}

func TestBackgroundMenu_QuestionArrivesWhileOpen(t *testing.T) {
	m, calls := menuModel(t, nil)
	now := menuClock(m)
	m.Update(ctrlZ)
	reply := sendQuestion(m, "main", qDatabase)
	out := viewText(m)
	if !strings.Contains(out, "Send this session") || !strings.Contains(out, "! 1 tool call(s) waiting for you") {
		t.Errorf("want the menu and the waiting line:\n%s", out)
	}
	m.Update(escKey)
	if m.backgroundMenuOpen() || m.activeQuestion == nil {
		t.Fatalf("menu %v, question %v; want the question only", m.backgroundMenuOpen(), m.activeQuestion != nil)
	}
	for _, k := range []tea.KeyPressMsg{escKey, tuitest.Text("1"), enterKey} {
		m.Update(k)
	}
	m.Update(tea.PasteMsg{Content: "text"})
	if len(reply) != 0 {
		t.Fatal("a key in the first second answered the question")
	}
	*now = now.Add(time.Second)
	m.Update(tuitest.Text("1"))
	if len(reply) != 1 {
		t.Error("the key had no effect after the first second")
	}
	if len(*calls) != 0 {
		t.Errorf("calls = %v", *calls)
	}
}

func TestBackgroundMenu_PolicyLeavesQuestion(t *testing.T) {
	m, calls := menuModel(t, nil)
	m.Update(ctrlZ)
	reply := sendQuestion(m, "main", qDatabase)
	cmd := update(m, tuitest.Text("1"))
	if len(reply) != 0 || len(*calls) != 1 || !isQuit(cmd) {
		t.Errorf("replies %d, calls %v, quit %v; want a detach and no reply", len(reply), *calls, isQuit(cmd))
	}
}

func TestBackgroundMenu_CtrlZAtAQuestionGuardsIt(t *testing.T) {
	m, _ := menuModel(t, nil)
	now := menuClock(m)
	reply := sendQuestion(m, "main", qDatabase)
	m.Update(ctrlZ)
	m.Update(tuitest.Text("1"))
	if m.backgroundMenuOpen() || len(reply) != 0 {
		t.Fatalf("menu %v, replies %d; want the question unanswered", m.backgroundMenuOpen(), len(reply))
	}
	*now = now.Add(time.Second)
	m.Update(tuitest.Text("1"))
	if len(reply) != 1 {
		t.Error("the key had no effect after a second")
	}
}

func TestParkedQuestion_DropsEarlyKeys(t *testing.T) {
	m := parkedModel(t)
	now := menuClock(m)
	m.Init()
	reply := sendQuestion(m, m.mainID, qDatabase)
	m.Update(tuitest.Text("1"))
	m.Update(escKey)
	if len(reply) != 0 {
		t.Fatal("a key in the first second answered the question")
	}
	*now = now.Add(time.Second)
	m.Update(tuitest.Text("1"))
	if len(reply) != 1 {
		t.Error("the key had no effect after the first second")
	}
}
