package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// inputLoop is the agent's input loop, used by the TUI and by headless JSONL
// mode. It waits for user input, adds it to the session history, saves it,
// and runs the agent. An input with Compact set runs a compaction instead, and
// one with ResumeParked set carries on from the parked call.
type inputLoop struct {
	a  *agent.Agent
	fe agent.Frontend
	// onRunEnd, when set, is called with the error of each run.
	onRunEnd func(error)

	mu     sync.Mutex
	cancel context.CancelCauseFunc // cancels the current run; nil between runs
}

// run handles input until ctx ends or the frontend has no more input.
func (l *inputLoop) run(ctx context.Context) {
	// warnedWriter is the last writer we reported a failure for, so the
	// "session not saved" notice shows once per session, not once per run.
	var warnedWriter *session.Writer
	for {
		in, err := l.fe.AwaitUserInput(ctx)
		if err != nil {
			return
		}

		// Re-fetch after blocking: the session and writer may have been
		// swapped (via /resume or /new) while we waited for input.
		sess := l.a.State.Session()
		writer := l.a.State.Writer()

		runErr := l.runOnce(ctx, sess, in)
		if l.onRunEnd != nil {
			l.onRunEnd(runErr)
		}

		if werr := writer.Err(); werr != nil && writer != warnedWriter {
			warnedWriter = writer
			slog.Error("session write failed", "session", sess.ID, "err", werr)
			// A notice, not EventError: EventError ends the TUI's in-flight
			// state and could drop a queued next run.
			l.fe.Emit(sess.ID, agent.Event{
				Kind:   agent.EventNotice,
				Notice: "session not saved: " + werr.Error(),
			})
		}

		// A denied call and a park are not failures. Either way, a swap queued
		// during the run applies now.
		if runErr != nil && !errors.Is(runErr, agent.ErrToolDenied) && !errors.Is(runErr, guard.ErrParked) {
			slog.Error("agent run failed", "err", runErr)
			if ctx.Err() != nil {
				return
			}
		}

		drainPendingSwap(l.a, l.fe)
	}
}

// runOnce adds in to sess and runs the agent. When in.Compact is set it
// compacts sess instead, and when in.ResumeParked is set it carries on from
// the parked call of sess. The run gets its own context, which cancelRun
// cancels. It is set before the message is added, so a cancel while images
// are attached also cancels the run.
func (l *inputLoop) runOnce(ctx context.Context, sess *session.Session, in agent.UserInput) error {
	runCtx, cancel := context.WithCancelCause(ctx)
	l.setCancel(cancel)
	defer func() {
		l.setCancel(nil)
		cancel(nil)
	}()

	if in.Compact {
		return l.a.CompactNow(runCtx, sess)
	}
	if in.ResumeParked {
		return l.a.ResumeParked(runCtx, sess)
	}
	l.a.AddUserMessage(sess, in)
	return l.a.Run(runCtx, sess)
}

func (l *inputLoop) setCancel(cancel context.CancelCauseFunc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancel = cancel
}

// cancelRun cancels the current run, if there is one. Subagents run inside
// it, so they stop with it. Only the TUI calls it: the cause lets the agent
// remove a run in which nothing happened yet (ADR-029).
func (l *inputLoop) cancelRun() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel(agent.ErrUserCancel)
		l.cancel = nil
	}
}

// drainPendingSwap applies a session swap queued while the agent was busy
// and tells the frontend about the new session.
func drainPendingSwap(a *agent.Agent, fe agent.Frontend) {
	tag, drainErr := a.State.DrainPending()
	if tag == "" {
		return
	}
	// After a failed swap this is the session still in use: the TUI already
	// shows the new one, so it is sent back to this one.
	cur := a.State.Session()
	if drainErr != nil {
		slog.Error("session swap failed", "tag", tag, "err", drainErr)
	}
	fe.Emit(cur.ID, agent.Event{Kind: agent.EventSessionSwapped})
	if drainErr != nil {
		fe.Emit(cur.ID, agent.Event{
			Kind:   agent.EventNotice,
			Notice: "session switch (" + tag + ") failed: " + drainErr.Error() + "; still in session " + cur.ID,
		})
	}
}
