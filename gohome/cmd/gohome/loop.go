package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type inputLoop struct {
	a        *agent.Agent
	fe       agent.Frontend
	onRunEnd func(outcome, text string)

	mu     sync.Mutex
	cancel context.CancelCauseFunc
}

func (l *inputLoop) run(ctx context.Context) {
	for {
		in, err := l.fe.AwaitUserInput(ctx)
		if err != nil {
			return
		}

		sess, writer := l.a.State.MarkBusy()
		runErr := l.runOnce(ctx, sess, in)

		writer.Len()
		if werr := writer.TakeErr(); werr != nil {
			slog.Error("session write failed", "session", sess.ID, "err", werr)
			l.fe.Emit(sess.ID, agent.Event{
				Kind:   agent.EventNotice,
				Notice: "session not saved: " + werr.Error(),
			})
		}
		outcome, text := runOutcome(runErr)
		if l.onRunEnd != nil {
			l.onRunEnd(outcome, text)
		}

		if outcome == outcomeError {
			slog.Error("agent run failed", "err", runErr)
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func (l *inputLoop) runOnce(ctx context.Context, sess *session.Session, in agent.UserInput) error {
	runCtx, cancel := context.WithCancelCause(ctx)
	l.setCancel(cancel)
	defer func() {
		l.setCancel(nil)
		cancel(nil)
	}()
	if in.Cancelled() {
		cancel(agent.ErrUserCancel)
	}

	if in.ResumeParked {
		return l.a.ResumeParked(runCtx, sess)
	}
	if sess.Parked != nil {
		return l.a.RefuseWhileParked(sess, in)
	}
	if in.Compact {
		return l.a.CompactNow(runCtx, sess)
	}
	l.a.AddUserMessage(sess, in)
	return l.a.Run(runCtx, sess)
}

func (l *inputLoop) setCancel(cancel context.CancelCauseFunc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancel = cancel
}

func (l *inputLoop) cancelRun() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel(agent.ErrUserCancel)
	}
}

const outcomeError = "error"

func runOutcome(err error) (outcome, text string) {
	switch {
	case err == nil:
		return "done", ""
	case errors.Is(err, tools.ErrParked):
		return "parked", ""
	case errors.Is(err, agent.ErrToolDenied):
		return "denied", ""
	case errors.Is(err, context.Canceled):
		return "cancelled", ""
	}
	return outcomeError, err.Error()
}
