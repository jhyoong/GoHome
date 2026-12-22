package tui

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

// approvalSpy is a minimal tea.Model that reports each ApprovalReqMsg it gets.
type approvalSpy struct{ got chan ApprovalReqMsg }

func (s approvalSpy) Init() tea.Cmd  { return nil }
func (s approvalSpy) View() tea.View { return tea.NewView("") }
func (s approvalSpy) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if req, ok := msg.(ApprovalReqMsg); ok {
		s.got <- req
	}
	return s, nil
}

// TestRequestApproval_CancelledCtxSendsNoPrompt verifies that a cancelled
// ctx returns Deny with ctx.Err() and never shows an approval prompt.
func TestRequestApproval_CancelledCtxSendsNoPrompt(t *testing.T) {
	spy := approvalSpy{got: make(chan ApprovalReqMsg, 1)}
	p := tea.NewProgram(spy, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	done := make(chan struct{})
	go func() {
		_, _ = p.Run()
		close(done)
	}()
	t.Cleanup(func() {
		p.Quit()
		<-done
	})

	f := NewFrontend()
	f.SetProgram(p)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dec, err := f.RequestApproval(ctx, guard.ApprovalRequest{SessionID: "main", Tool: "shell"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err: got %v, want context.Canceled", err)
	}
	if dec.Outcome != guard.Deny {
		t.Errorf("outcome: got %q, want Deny", dec.Outcome)
	}

	select {
	case req := <-spy.got:
		t.Errorf("approval prompt sent after cancel: %+v", req.Req)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestCancelClearsApprovals verifies that cancelling the run
// denies the active and queued approval prompts and clears both.
func TestCancelClearsApprovals(t *testing.T) {
	m := sizedModel(80, 24)
	active := make(chan guard.ApprovalDecision, 1)
	queued := make(chan guard.ApprovalDecision, 1)
	m.Update(ApprovalReqMsg{Req: guard.ApprovalRequest{SessionID: "main", Tool: "shell"}, Reply: active})
	m.Update(ApprovalReqMsg{Req: guard.ApprovalRequest{SessionID: "main", Tool: "write"}, Reply: queued})
	if m.activeApproval == nil || len(m.promptQueue) != 1 {
		t.Fatalf("setup: active=%v queue=%d", m.activeApproval != nil, len(m.promptQueue))
	}

	m.cancelRun()

	if m.activeApproval != nil {
		t.Error("activeApproval not cleared")
	}
	if len(m.promptQueue) != 0 {
		t.Errorf("promptQueue: got %d, want 0", len(m.promptQueue))
	}
	if dec := requireReply(t, active); dec.Outcome != guard.Deny {
		t.Errorf("active reply: got %q, want Deny", dec.Outcome)
	}
	if dec := requireReply(t, queued); dec.Outcome != guard.Deny {
		t.Errorf("queued reply: got %q, want Deny", dec.Outcome)
	}
}

// TestSpinnerShowsWaitingForApproval verifies that the spinner says it is
// waiting while an approval prompt is open, and moves on once it is resolved.
func TestSpinnerShowsWaitingForApproval(t *testing.T) {
	m := sizedModel(80, 24)
	m.spinner.Start("Generating...")

	reply := make(chan guard.ApprovalDecision, 1)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.Update(ApprovalReqMsg{Req: guard.ApprovalRequest{SessionID: "main", Tool: "shell"}, Reply: reply})
	if got := m.spinnerText(now.Add(2 * time.Second)); got != "Waiting for approval · 2.0s" {
		t.Errorf("spinner text with approval open = %q, want %q", got, "Waiting for approval · 2.0s")
	}

	now = now.Add(5 * time.Second)
	m.resolveApproval(guard.ApprovalDecision{Outcome: guard.AllowOnce})
	if got := m.spinnerText(now); got != "Processing · 0.0s" {
		t.Errorf("spinner text after allow = %q, want %q", got, "Processing · 0.0s")
	}
}

// msgSpy is a tea.Model that reports every AgentEventMsg, ApprovalReqMsg
// and QuestionReqMsg it gets, in order. When block is not nil, Update waits on it first.
type msgSpy struct {
	got   chan tea.Msg
	block chan struct{}
}

func (s msgSpy) Init() tea.Cmd  { return nil }
func (s msgSpy) View() tea.View { return tea.NewView("") }
func (s msgSpy) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case AgentEventMsg, ApprovalReqMsg, QuestionReqMsg:
		if s.block != nil {
			<-s.block
		}
		s.got <- msg
	}
	return s, nil
}

// spyReady is sent once to wait until the program runs. msgSpy ignores it.
type spyReady struct{}

// startSpy runs a program with spy and returns a Frontend wired to it and a
// function that quits the program and waits for Run to end.
func startSpy(t *testing.T, spy msgSpy) (*Frontend, *tea.Program, func()) {
	t.Helper()
	p := tea.NewProgram(spy, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	done := make(chan struct{})
	go func() {
		_, _ = p.Run()
		close(done)
	}()
	// Send blocks until the event loop takes the message, so Run has
	// started after it. p.Quit is a no-op before that.
	p.Send(spyReady{})
	var once sync.Once
	stop := func() {
		once.Do(func() {
			p.Quit()
			<-done
		})
	}
	t.Cleanup(stop)
	f := NewFrontend()
	f.SetProgram(p)
	return f, p, stop
}

// nextMsg returns the next message the spy got, or fails after 2 s.
func nextMsg(t *testing.T, got <-chan tea.Msg) tea.Msg {
	t.Helper()
	select {
	case msg := <-got:
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a message")
		return nil
	}
}

func tokenDelta(sessionID, text string) agent.Event {
	return agent.Event{Kind: agent.EventTokenDelta, SessionID: sessionID, TextDelta: text}
}

func TestMergeDelta(t *testing.T) {
	tok := func(sid, text string) AgentEventMsg {
		return AgentEventMsg{SessionID: sid, Ev: tokenDelta(sid, text)}
	}
	think := func(sid, text string) AgentEventMsg {
		return AgentEventMsg{SessionID: sid, Ev: agent.Event{Kind: agent.EventThinkingDelta, SessionID: sid, ThinkingDelta: text}}
	}
	tests := []struct {
		name string
		in   []AgentEventMsg
		want []AgentEventMsg
	}{
		{"empty", []AgentEventMsg{tok("a", "x")}, []AgentEventMsg{tok("a", "x")}},
		{"same session token joins", []AgentEventMsg{tok("a", "x"), tok("a", "y")}, []AgentEventMsg{tok("a", "xy")}},
		{"same session thinking joins", []AgentEventMsg{think("a", "x"), think("a", "y")}, []AgentEventMsg{think("a", "xy")}},
		{"other kind appends", []AgentEventMsg{think("a", "x"), tok("a", "y")}, []AgentEventMsg{think("a", "x"), tok("a", "y")}},
		{"other session appends", []AgentEventMsg{tok("a", "x"), tok("b", "y")}, []AgentEventMsg{tok("a", "x"), tok("b", "y")}},
		{"joins only the last", []AgentEventMsg{tok("a", "x"), tok("b", "y"), tok("a", "z")}, []AgentEventMsg{tok("a", "x"), tok("b", "y"), tok("a", "z")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var pending []AgentEventMsg
			for _, msg := range tt.in {
				pending = mergeDelta(pending, msg)
			}
			if !reflect.DeepEqual(pending, tt.want) {
				t.Errorf("got %+v, want %+v", pending, tt.want)
			}
		})
	}
}

// TestEmitMergesDeltas verifies that many quick deltas reach the TUI as
// fewer messages with the same text, and the next event comes after them.
func TestEmitMergesDeltas(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 256)}
	f, _, _ := startSpy(t, spy)

	for range 100 {
		f.Emit("main", tokenDelta("main", "a"))
	}
	f.Emit("main", agent.Event{Kind: agent.EventTurnDone, SessionID: "main"})

	var text strings.Builder
	deltas := 0
	for {
		msg, ok := nextMsg(t, spy.got).(AgentEventMsg)
		if !ok {
			t.Fatalf("unexpected message %T", msg)
		}
		if msg.Ev.Kind == agent.EventTurnDone {
			break
		}
		if msg.Ev.Kind != agent.EventTokenDelta {
			t.Fatalf("unexpected kind %q", msg.Ev.Kind)
		}
		deltas++
		text.WriteString(msg.Ev.TextDelta)
	}
	if deltas >= 100 {
		t.Errorf("deltas: got %d messages, want fewer than 100", deltas)
	}
	if text.String() != strings.Repeat("a", 100) {
		t.Errorf("text: got %q (%d bytes), want 100 a", text.String(), text.Len())
	}
	select {
	case msg := <-spy.got:
		t.Errorf("message after TurnDone: %+v", msg)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestEmitFlushesLoneDelta verifies that a delta with nothing after it is
// still sent.
func TestEmitFlushesLoneDelta(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 8)}
	f, _, _ := startSpy(t, spy)

	f.Emit("main", tokenDelta("main", "hi"))
	msg := nextMsg(t, spy.got)
	if ev, ok := msg.(AgentEventMsg); !ok || ev.Ev.TextDelta != "hi" {
		t.Errorf("got %+v, want the delta %q", msg, "hi")
	}
}

// TestEmitKeepsOrderAcrossSessions verifies that deltas of different
// sessions are not merged across each other.
func TestEmitKeepsOrderAcrossSessions(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 8)}
	f, _, _ := startSpy(t, spy)

	f.Emit("a", tokenDelta("a", "1"))
	f.Emit("b", tokenDelta("b", "2"))
	f.Emit("a", tokenDelta("a", "3"))

	want := []struct{ sid, text string }{{"a", "1"}, {"b", "2"}, {"a", "3"}}
	for i, w := range want {
		msg, ok := nextMsg(t, spy.got).(AgentEventMsg)
		if !ok || msg.SessionID != w.sid || msg.Ev.TextDelta != w.text {
			t.Errorf("message %d: got %+v, want %s %q", i, msg, w.sid, w.text)
		}
	}
}

// TestApprovalComesAfterEarlierDeltas verifies that an approval request
// reaches the TUI after the deltas emitted before it.
func TestApprovalComesAfterEarlierDeltas(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 8)}
	f, _, _ := startSpy(t, spy)

	f.Emit("main", tokenDelta("main", "x"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = f.RequestApproval(ctx, guard.ApprovalRequest{SessionID: "main", Tool: "shell"})
	}()

	if msg, ok := nextMsg(t, spy.got).(AgentEventMsg); !ok || msg.Ev.TextDelta != "x" {
		t.Errorf("first message: got %+v, want the delta %q", msg, "x")
	}
	req, ok := nextMsg(t, spy.got).(ApprovalReqMsg)
	if !ok {
		t.Fatalf("second message: got %T, want ApprovalReqMsg", req)
	}
	req.Reply <- guard.ApprovalDecision{Outcome: guard.AllowOnce}
	<-done
}

// TestDeltaEmitDoesNotBlock verifies that delta Emits return while the TUI
// is stuck in Update and a timer flush is stuck in Send.
func TestDeltaEmitDoesNotBlock(t *testing.T) {
	block := make(chan struct{})
	spy := msgSpy{got: make(chan tea.Msg, 1024), block: block}
	f, _, _ := startSpy(t, spy)
	defer close(block)

	// Two sessions give two messages: the spy blocks in Update on the
	// first, so the flush is stuck in Send on the second.
	f.Emit("a", tokenDelta("a", "1"))
	f.Emit("b", tokenDelta("b", "2"))
	time.Sleep(3 * deltaFlushInterval)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			f.Emit("main", tokenDelta("main", "a"))
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("1000 delta Emits did not return within 5 s")
	}
}

// TestApprovalAfterDeltaWhileFlushBlocked verifies the order rule when a
// timer flush holds sendMu: a delta emitted before RequestApproval still
// reaches the TUI first.
func TestApprovalAfterDeltaWhileFlushBlocked(t *testing.T) {
	block := make(chan struct{})
	spy := msgSpy{got: make(chan tea.Msg, 16), block: block}
	f, _, _ := startSpy(t, spy)

	// The spy blocks on "1", so the flush holds sendMu in Send of "2".
	f.Emit("a", tokenDelta("a", "1"))
	f.Emit("b", tokenDelta("b", "2"))
	time.Sleep(3 * deltaFlushInterval)

	f.Emit("main", tokenDelta("main", "x"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = f.RequestApproval(ctx, guard.ApprovalRequest{SessionID: "main", Tool: "shell"})
	}()
	time.Sleep(3 * deltaFlushInterval)
	close(block)

	for _, want := range []string{"1", "2", "x"} {
		if msg, ok := nextMsg(t, spy.got).(AgentEventMsg); !ok || msg.Ev.TextDelta != want {
			t.Fatalf("got %+v, want the delta %q", msg, want)
		}
	}
	req, ok := nextMsg(t, spy.got).(ApprovalReqMsg)
	if !ok {
		t.Fatalf("got %T, want ApprovalReqMsg", req)
	}
	req.Reply <- guard.ApprovalDecision{Outcome: guard.AllowOnce}
	<-done
}

// TestEmitAfterQuit verifies that Emit returns without a panic once the
// program has quit, for deltas waiting to be sent and for other events.
func TestEmitAfterQuit(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 64)}
	f, _, stop := startSpy(t, spy)

	f.Emit("main", tokenDelta("main", "before"))
	stop()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 10 {
			f.Emit("main", tokenDelta("main", "a"))
		}
		f.Emit("main", agent.Event{Kind: agent.EventTurnDone, SessionID: "main"})
		// Wait for the armed flush to run against the stopped program.
		time.Sleep(3 * deltaFlushInterval)
		f.Emit("main", agent.Event{Kind: agent.EventTurnDone, SessionID: "main"})
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Emit blocked after quit")
	}

	// The armed flush must run and return: flushArmed goes false when it
	// takes pending, and sendMu is free once its Send calls have returned.
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		armed := f.flushArmed
		f.mu.Unlock()
		if !armed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("flush timer did not run after quit")
		}
		time.Sleep(time.Millisecond)
	}
	locked := make(chan struct{})
	go func() {
		f.sendMu.Lock()
		defer f.sendMu.Unlock()
		close(locked)
	}()
	select {
	case <-locked:
	case <-time.After(2 * time.Second):
		t.Fatal("flush still holds sendMu after quit")
	}
}

// Emit sets the event's session ID from its argument, so callers need not.
func TestEmitSetsSessionID(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 8)}
	f, _, _ := startSpy(t, spy)

	f.Emit("s1", agent.Event{Kind: agent.EventNotice, Notice: "hi"})
	if msg, ok := nextMsg(t, spy.got).(AgentEventMsg); !ok || msg.Ev.SessionID != "s1" {
		t.Errorf("got %+v, want an event of session s1", msg)
	}
}
