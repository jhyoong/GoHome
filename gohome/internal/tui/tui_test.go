package tui_test

import (
	"bytes"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

func TestInputTextareaSubmit(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	received := make(chan string, 1)
	go func() {
		select {
		case in := <-fe.InputCh():
			received <- in.Text
		case <-time.After(3 * time.Second):
			received <- ""
		}
	}()

	tm.Type("world")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	got := <-received
	if got != "world" {
		t.Fatalf("expected input channel to receive %q, got %q", "world", got)
	}

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("world"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestAgentEventThinkingDelta(t *testing.T) {
	m := newSized()
	m.StartRunForTest()
	m = sendEv(m, "main", agent.Event{Kind: agent.EventThinkingDelta, ThinkingDelta: "reasoning about the problem"})
	requireView(t, m, "Thinking ·")
}

func TestFileSearchResultMsgShowsPopup(t *testing.T) {
	m := typeKeys(newSized(), "@mod")
	m = apply(m, tui.FileSearchResultMsg{
		Query:   "mod",
		Results: []tui.ScoredResult{{Path: "go.mod", Score: 0}, {Path: "internal/tui/model.go", Score: 50}},
	})
	requireView(t, m, "model.go")
	requireView(t, m, "go.mod")
}

func TestPendingQueue_EnterWhileStreaming(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	m.StartRunForTest()
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventTokenDelta,
		SessionID: "main",
		TextDelta: "working on it...",
	}})

	tm.Type("steer msg")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Message pending: the model reads it after the current step"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))

	tm.Type("fix the tests")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Queued:")) && bytes.Contains(out, []byte("fix the tests"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestPendingQueue_DequeueOnRunDone(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	m.StartRunForTest()
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	received := make(chan string, 2)
	go func() {
		for in := range fe.InputCh() {
			received <- in.Text
		}
	}()

	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventTokenDelta,
		SessionID: "main",
		TextDelta: "response",
	}})

	tm.Type("steer msg")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Message pending: the model reads it after the current step"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))

	tm.Type("queued msg")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventSteerDelivered,
		SessionID: "main",
		SteerText: "steer msg",
	}})
	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventRunDone,
		SessionID: "main",
	}})

	select {
	case got := <-received:
		if got != "queued msg" {
			t.Errorf("dequeued message: got %q, want %q", got, "queued msg")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for dequeued message")
	}
}

func TestSpinnerStartsOnSend(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	go func() {
		for range fe.InputCh() {
		}
	}()

	tm.Type("hello")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Sending ·"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestViewportScrollback(t *testing.T) {
	m := newSized()
	for _, text := range []string{"alpha", "beta", "gamma", "delta", "epsilon"} {
		m = sendEv(m, "main", agent.Event{Kind: agent.EventTokenDelta, TextDelta: text + "\n"})
	}
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	requireView(t, m, "epsilon")
}
