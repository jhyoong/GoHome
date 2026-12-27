package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

var (
	_ agent.Frontend     = (*Frontend)(nil)
	_ guard.Frontend     = (*Frontend)(nil)
	_ agent.ChildSteerer = (*Frontend)(nil)
	_ tools.Asker        = (*Frontend)(nil)
)

type AgentEventMsg struct {
	SessionID string
	Ev        agent.Event
	diff      string
}

func newAgentEvent(sessionID string, ev agent.Event) AgentEventMsg {
	ev.SessionID = sessionID
	msg := AgentEventMsg{SessionID: sessionID, Ev: ev}
	if (ev.Kind == agent.EventToolCallDone || ev.Kind == agent.EventToolStarted) && ev.ToolName == "edit" {
		file := readTargetFile(ev.ToolName, json.RawMessage(ev.InputJSON), ev.Dir)
		msg.diff, _ = showControls(file.diff)
	}
	return msg
}

type ExternalEditorMsg struct {
	Content string
	Err     error
}

const deltaFlushInterval = 16 * time.Millisecond

type Frontend struct {
	prog *tea.Program
	// Never take sendMu inside Update.
	sendMu     sync.Mutex
	mu         sync.Mutex
	pending    []AgentEventMsg
	flushArmed bool
	input      chan agent.UserInput
	steer      chan string
	childSteer chan string
	detached   chan struct{}
	bg         background
}

func NewFrontend() *Frontend {
	return &Frontend{
		input:      make(chan agent.UserInput),
		steer:      make(chan string, 1),
		childSteer: make(chan string, 1),
		detached:   make(chan struct{}),
	}
}

func (f *Frontend) SteerCh() <-chan string {
	return f.steer
}

func (f *Frontend) ChildSteerCh() <-chan string {
	return f.childSteer
}

func (f *Frontend) SetProgram(p *tea.Program) {
	f.prog = p
}

func (f *Frontend) Emit(sessionID string, ev agent.Event) {
	if f.isDetached() {
		f.bg.sudo.DropRejected(ev)
		return
	}
	if f.prog == nil {
		return
	}
	msg := newAgentEvent(sessionID, ev)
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

func (f *Frontend) deliver(msg tea.Msg) {
	if !f.isDetached() {
		f.prog.Send(msg)
	}
}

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

func (f *Frontend) RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	if err := ctx.Err(); err != nil {
		return guard.ApprovalDecision{Outcome: guard.Deny}, err
	}
	if f.isDetached() {
		return f.decideBackground(req)
	}
	if f.prog == nil {
		return guard.ApprovalDecision{Outcome: guard.Deny}, fmt.Errorf("tui: no program wired")
	}
	msg := newApprovalReq(req)
	f.send(msg)
	return f.awaitDecision(ctx, req, msg.reply)
}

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

func (f *Frontend) AskUser(ctx context.Context, req tools.QuestionRequest) ([]tools.Answer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.isDetached() {
		return nil, f.decideQuestion()
	}
	if f.prog == nil {
		return nil, fmt.Errorf("tui: no program wired")
	}
	msg := newQuestionReq(req)
	f.send(msg)
	r, ok, err := awaitReply(ctx, f.detached, msg.reply)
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
