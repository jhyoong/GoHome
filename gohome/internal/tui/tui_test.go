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

func TestSkeletonRender(t *testing.T) {
	m := tui.New(nil, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	// The editor border must be visible on startup.
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("─"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestSessionViewTimelineRender(t *testing.T) {
	m := tui.New(nil, "")
	// Add a user entry to the focused "main" session.
	m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "hello"})

	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("hello"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestAgentEventTokenDelta(t *testing.T) {
	m := tui.New(nil, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventTokenDelta,
		SessionID: "main",
		TextDelta: "hi",
	}})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("hi"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestInputTextareaSubmit(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	// Read the submitted text from the input channel in a goroutine.
	received := make(chan string, 1)
	go func() {
		select {
		case s := <-fe.InputCh():
			received <- s
		case <-time.After(3 * time.Second):
			received <- ""
		}
	}()

	// Type "world" then Enter.
	tm.Type("world")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Assert the input channel received the text.
	got := <-received
	if got != "world" {
		t.Fatalf("expected input channel to receive %q, got %q", "world", got)
	}

	// Assert the user entry appears in the rendered view.
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("world"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestAgentEventThinkingDelta(t *testing.T) {
	m := tui.New(nil, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:          agent.EventThinkingDelta,
		SessionID:     "main",
		ThinkingDelta: "reasoning about the problem",
	}})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Thinking ·"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestFileSearchResultMsgShowsPopup(t *testing.T) {
	m := tui.New(nil, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	// Type @mod to activate file search mode, then send results directly
	// so the test does not depend on platform-specific find/fd commands.
	tm.Type("@mod")
	tm.Send(tui.FileSearchResultMsg{
		Query:   "mod",
		Results: []tui.ScoredResult{{Path: "go.mod", Score: 0}, {Path: "internal/tui/model.go", Score: 50}},
	})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("model.go")) || bytes.Contains(out, []byte("go.mod"))
	}, teatest.WithDuration(3*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestPendingQueue_EnterWhileStreaming(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	// Start a streaming session by sending a token delta (sets InFlight).
	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventTokenDelta,
		SessionID: "main",
		TextDelta: "working on it...",
	}})

	// First message fills the steer channel (buffer 1).
	tm.Type("steer msg")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Message pending: the model reads it after the current step"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))

	// Second message: steer channel is full, so falls back to pending queue.
	tm.Type("fix the tests")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// The message should appear in the pending queue.
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Queued:")) && bytes.Contains(out, []byte("fix the tests"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestPendingQueue_DequeueOnRunDone(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	// Read input channel in background.
	received := make(chan string, 2)
	go func() {
		for s := range fe.InputCh() {
			received <- s
		}
	}()

	// Start streaming.
	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventTokenDelta,
		SessionID: "main",
		TextDelta: "response",
	}})

	// First message fills the steer channel (buffer 1).
	tm.Type("steer msg")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Message pending: the model reads it after the current step"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))

	// Second message: steer channel full, goes to pending queue.
	tm.Type("queued msg")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// End the run -- should auto-dequeue pending messages.
	tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventRunDone,
		SessionID: "main",
	}})

	// The dequeued message should arrive on the input channel.
	select {
	case got := <-received:
		if got != "queued msg" {
			t.Errorf("dequeued message: got %q, want %q", got, "queued msg")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for dequeued message")
	}
}

// TestSpinnerStartsOnSend verifies the spinner shows "Sending" immediately
// after submitting a message, before any streaming events arrive.
func TestSpinnerStartsOnSend(t *testing.T) {
	fe := tui.NewFrontend()
	m := tui.New(fe, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	// Drain the input channel so sendInputCmd does not block.
	go func() {
		for range fe.InputCh() {
		}
	}()

	// Type a message and press Enter.
	tm.Type("hello")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// The spinner should appear with "Sending" before any streaming events.
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("Sending ·"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func TestViewportScrollback(t *testing.T) {
	m := tui.New(nil, "")
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(80, 24))
	t.Cleanup(func() {
		_ = tm.Quit()
	})

	// Send several agent token-delta events to populate the timeline.
	// Send PgUp/PgDown in between to verify scroll keys do not crash.
	entries := []string{"alpha", "beta", "gamma", "delta", "epsilon"}
	for _, text := range entries {
		tm.Send(tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventTokenDelta,
			SessionID: "main",
			TextDelta: text + "\n",
		}})
	}
	tm.Send(tea.KeyPressMsg{Code: tea.KeyPgUp})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyPgDown})

	// The latest content should appear in the accumulated output.
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains(out, []byte("epsilon"))
	}, teatest.WithDuration(2*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}
