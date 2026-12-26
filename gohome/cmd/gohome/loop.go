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
	onRunEnd func(error)

	mu         sync.Mutex
	cancel     context.CancelCauseFunc
	cancelNext bool
}

func (l *inputLoop) run(ctx context.Context) {
	var warnedWriter *session.Writer
	for {
		in, err := l.fe.AwaitUserInput(ctx)
		if err != nil {
			return
		}

		sess := l.a.State.Session()
		writer := l.a.State.Writer()

		runErr := l.runOnce(ctx, sess, in)

		writer.Len()
		if werr := writer.Err(); werr != nil && writer != warnedWriter {
			warnedWriter = writer
			slog.Error("session write failed", "session", sess.ID, "err", werr)
			l.fe.Emit(sess.ID, agent.Event{
				Kind:   agent.EventNotice,
				Notice: "session not saved: " + werr.Error(),
			})
		}
		if l.onRunEnd != nil {
			l.onRunEnd(runErr)
		}

		if runErr != nil && !errors.Is(runErr, agent.ErrToolDenied) && !errors.Is(runErr, tools.ErrParked) {
			slog.Error("agent run failed", "err", runErr)
			if ctx.Err() != nil {
				return
			}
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
	if cancel != nil && l.cancelNext {
		l.cancelNext = false
		l.cancelLocked()
	}
}

func (l *inputLoop) cancelRun() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancelLocked()
}

func (l *inputLoop) cancelLocked() bool {
	if l.cancel == nil {
		return false
	}
	l.cancel(agent.ErrUserCancel)
	l.cancel = nil
	return true
}

func (l *inputLoop) cancelRunOrNext() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.cancelLocked() {
		l.cancelNext = true
	}
}

func (l *inputLoop) dropCancel() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancelNext = false
}
