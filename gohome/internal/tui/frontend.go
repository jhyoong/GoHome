package tui

import (
	"context"
	"fmt"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// Compile-time assertions: Frontend implements agent.Frontend and
// guard.Frontend, can steer subagents, and can ask the user questions.
var (
	_ agent.Frontend     = (*Frontend)(nil)
	_ guard.Frontend     = (*Frontend)(nil)
	_ agent.ChildSteerer = (*Frontend)(nil)
	_ tools.Asker        = (*Frontend)(nil)
)

// AgentEventMsg wraps an agent.Event for delivery to the Bubble Tea update loop.
// It is exported so tests can send it directly via tm.Send.
type AgentEventMsg struct {
	SessionID string
	Ev        agent.Event
}

// ExternalEditorMsg is sent when the external editor process exits.
type ExternalEditorMsg struct {
	Content string
	Err     error
}

// deltaFlushInterval is how long token and thinking deltas wait in Frontend
// before they go to the TUI as one message.
const deltaFlushInterval = 16 * time.Millisecond

// Frontend bridges the agent layer and the Bubble Tea program.
// It implements agent.Frontend. After Detach it serves the agent without a
// program (see background.go).
type Frontend struct {
	prog *tea.Program
	// sendMu is held while sending, so messages keep their order. Lock it
	// before mu.
	sendMu sync.Mutex
	// mu guards pending, flushArmed and bg.
	mu sync.Mutex
	// pending holds merged deltas not yet sent, in emit order.
	pending []AgentEventMsg
	// flushArmed is true while a flush timer is set and has not yet taken
	// pending.
	flushArmed bool
	input      chan agent.UserInput
	steer      chan string
	// childSteer carries steers typed in the view of the running subagent.
	childSteer chan string
	// detached is closed by Detach, after it has set bg.
	detached chan struct{}
	bg       background
}

// NewFrontend creates a Frontend ready to be wired to a tea.Program.
func NewFrontend() *Frontend {
	return &Frontend{
		input:      make(chan agent.UserInput),
		steer:      make(chan string, 1),
		childSteer: make(chan string, 1),
		detached:   make(chan struct{}),
	}
}

// SteerCh returns the channel used for mid-turn steering messages.
func (f *Frontend) SteerCh() <-chan string {
	return f.steer
}

// ChildSteerCh returns the channel used to steer the running subagent.
func (f *Frontend) ChildSteerCh() <-chan string {
	return f.childSteer
}

// SetProgram wires the tea.Program so that Emit can send messages to it.
func (f *Frontend) SetProgram(p *tea.Program) {
	f.prog = p
}

// Emit implements agent.Frontend. It is safe to call concurrently. Token and
// thinking deltas are merged and sent every 16 ms, so they do not wait for
// the TUI. Any other event first sends the waiting deltas, then waits until
// the TUI takes it. Once Run has cancelled the program's context (on its way
// out, after the event loop ends), tea.Program.Send returns at once, so after
// Run returns Emit does not block. In the short gap between the end of the
// event loop and that cancel, a non-delta Emit can wait until the cancel.
// After Detach, Emit sends nothing.
func (f *Frontend) Emit(sessionID string, ev agent.Event) {
	if f.isDetached() {
		f.dropRejectedPassword(ev)
		return
	}
	if f.prog == nil {
		return
	}
	ev.SessionID = sessionID
	msg := AgentEventMsg{SessionID: sessionID, Ev: ev}
	if !isDelta(ev.Kind) {
		f.send(msg)
		return
	}
	f.mu.Lock()
	f.pending = mergeDelta(f.pending, msg)
	if !f.flushArmed {
		f.flushArmed = true
		time.AfterFunc(deltaFlushInterval, f.flush)
	}
	f.mu.Unlock()
}

// send sends the waiting deltas in order, then msg. It blocks until the
// TUI takes msg or the program has quit. After Detach it drops them.
func (f *Frontend) send(msg tea.Msg) {
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	f.mu.Lock()
	pending := f.pending
	f.pending = nil
	f.mu.Unlock()
	for _, m := range pending {
		f.deliver(m)
	}
	f.deliver(msg)
}

// deliver sends msg to the TUI, or drops it after Detach. The caller holds
// sendMu.
func (f *Frontend) deliver(msg tea.Msg) {
	if !f.isDetached() {
		f.prog.Send(msg)
	}
}

// flush sends the waiting deltas. It runs from the timer that Emit arms.
// It takes pending under sendMu, so a send that started first has already
// sent its deltas, and one that starts later finds pending empty.
func (f *Frontend) flush() {
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	f.mu.Lock()
	pending := f.pending
	f.pending = nil
	f.flushArmed = false
	f.mu.Unlock()
	for _, m := range pending {
		f.deliver(m)
	}
}

// mergeDelta adds the delta msg to pending. It joins the text into the last
// message when that has the same session and kind; otherwise it appends.
func mergeDelta(pending []AgentEventMsg, msg AgentEventMsg) []AgentEventMsg {
	if n := len(pending); n > 0 {
		last := &pending[n-1]
		if last.SessionID == msg.SessionID && last.Ev.Kind == msg.Ev.Kind {
			switch msg.Ev.Kind {
			case agent.EventTokenDelta:
				last.Ev.TextDelta += msg.Ev.TextDelta
				return pending
			case agent.EventThinkingDelta:
				last.Ev.ThinkingDelta += msg.Ev.ThinkingDelta
				return pending
			}
		}
	}
	return append(pending, msg)
}

// RequestApproval implements agent.Frontend and guard.Frontend.
// It sends an ApprovalReqMsg to the Bubble Tea loop and blocks until the UI
// resolves the prompt, ctx is cancelled or the frontend is detached. After
// Detach the background policy decides.
// If no program has been wired (f.prog == nil) and the frontend is not
// detached, it returns Deny immediately rather than blocking until context
// cancellation.
func (f *Frontend) RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	// A cancelled run must not show a prompt nobody will wait for.
	if err := ctx.Err(); err != nil {
		return guard.ApprovalDecision{Outcome: guard.Deny}, err
	}
	if f.isDetached() {
		return f.decideBackground(req)
	}
	if f.prog == nil {
		return guard.ApprovalDecision{Outcome: guard.Deny}, fmt.Errorf("tui: no program wired")
	}
	reply := make(chan guard.ApprovalDecision, 1)
	f.send(ApprovalReqMsg{Req: req, Reply: reply})
	return f.awaitDecision(ctx, req, reply)
}

// awaitDecision waits for the answer to an approval prompt. When the frontend
// is detached first, the background policy decides.
func (f *Frontend) awaitDecision(ctx context.Context, req guard.ApprovalRequest, reply <-chan guard.ApprovalDecision) (guard.ApprovalDecision, error) {
	dec, ok, err := awaitReply(ctx, f.detached, reply)
	switch {
	case err != nil:
		return guard.ApprovalDecision{Outcome: guard.Deny}, err
	case ok:
		return dec, nil
	}
	return f.decideBackground(req)
}

// awaitReply waits for the answer to a prompt. When the frontend is detached
// first, a cancelled run and then an answer already given still count;
// otherwise ok is false and nobody will answer.
func awaitReply[T any](ctx context.Context, detached <-chan struct{}, reply <-chan T) (r T, ok bool, err error) {
	select {
	case r = <-reply:
		return r, true, nil
	case <-ctx.Done():
		return r, false, ctx.Err()
	case <-detached:
	}
	if err := ctx.Err(); err != nil {
		return r, false, err
	}
	select {
	case r = <-reply:
		return r, true, nil
	default:
		return r, false, nil
	}
}

// AskUser implements tools.Asker. It shows the questions and blocks until the
// user answers or dismisses them (tools.ErrStopRun), ctx is cancelled or the
// frontend is detached. After Detach the background policy decides.
func (f *Frontend) AskUser(ctx context.Context, req tools.QuestionRequest) ([]tools.Answer, error) {
	// A cancelled run must not show a prompt nobody will wait for.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.isDetached() {
		return nil, f.decideQuestion()
	}
	if f.prog == nil {
		return nil, fmt.Errorf("tui: no program wired")
	}
	reply := make(chan QuestionReply, 1)
	f.send(QuestionReqMsg{Req: req, Reply: reply})
	r, ok, err := awaitReply(ctx, f.detached, reply)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, f.decideQuestion()
	case r.Stop:
		return nil, tools.ErrStopRun
	}
	return r.Answers, nil
}

// AwaitUserInput implements agent.Frontend. It blocks until the user submits
// text via the TUI input, ctx is cancelled or the frontend is detached. After
// Detach it returns the messages still to be sent, then ErrBackgroundDone.
func (f *Frontend) AwaitUserInput(ctx context.Context) (agent.UserInput, error) {
	if f.isDetached() {
		return f.nextBackgroundInput(ctx)
	}
	select {
	case in := <-f.input:
		return in, nil
	case <-ctx.Done():
		return agent.UserInput{}, ctx.Err()
	case <-f.detached:
		return f.nextBackgroundInput(ctx)
	}
}
