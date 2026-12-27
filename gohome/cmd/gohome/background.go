package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

const backgroundSupported = runtime.GOOS != "windows"

var errNoBackground = errors.New("background runs are not supported on Windows yet")

func enterBackground(g *guard.Guard, lock *session.Lock, fe *tui.Frontend, p tui.BackgroundPolicy, queued []agent.UserInput, sudoPassword string) (tui.BackgroundPolicy, error) {
	if p == tui.BackgroundPark && g.Yolo() {
		p = tui.BackgroundYolo
	}
	if err := lock.Update(session.LockInfo{PID: os.Getpid(), Mode: session.LockBackground, Policy: string(p)}); err != nil {
		return p, fmt.Errorf("cannot update the session lock: %w", err)
	}
	detach(g, fe, p, queued, sudoPassword)
	return p, nil
}

func detach(g *guard.Guard, fe *tui.Frontend, p tui.BackgroundPolicy, queued []agent.UserInput, sudoPassword string) {
	switch p {
	case tui.BackgroundAuto:
		g.SetAuto(true)
	case tui.BackgroundYolo:
		g.SetYolo(true)
	}
	fe.Detach(p, queued, sudoPassword)
}

func hangUp(g *guard.Guard, lock *session.Lock, fe *tui.Frontend, queued []agent.UserInput, sudoPassword string) {
	p, err := enterBackground(g, lock, fe, tui.BackgroundPark, queued, sudoPassword)
	if err != nil {
		slog.Error("going to the background", "err", err)
		detach(g, fe, p, queued, sudoPassword)
	}
	slog.Info("terminal lost, running in the background", "policy", p)
}

func terminalLost(err error) bool {
	return backgroundSupported && errors.Is(err, tea.ErrProgramKilled) &&
		!errors.Is(err, tea.ErrInterrupted) && !errors.Is(err, tea.ErrProgramPanic)
}

func waitInBackground(msg, logPath string, wg *sync.WaitGroup, state *agent.SessionState) string {
	if msg != "" {
		fmt.Println(msg)
	}
	if err := redirectStdio(logPath); err != nil {
		slog.Error("cannot let go of the terminal", "err", err)
	}
	wg.Wait()
	return endReason(state, session.EndBackgroundDone)
}

func endReason(state *agent.SessionState, reason string) string {
	if state.Session().Parked != nil {
		return session.EndParked
	}
	return reason
}

func detachMessage(pid int, p tui.BackgroundPolicy, sessionID, logPath string) string {
	msg := fmt.Sprintf(`gohome is now running in the background (pid %d, policy: %s).
You can close this terminal or disconnect.
Ctrl+C here stops the run.
Watch or take over from another terminal with: gohome --session %s`, pid, p, sessionID)
	if logPath != "" {
		msg += "\nLog: " + logPath
	}
	return msg
}

func unreadNote(text string) string {
	if text == "" {
		return ""
	}
	return "\nThe subagent has not read your message yet. If it ends first, the message is lost:\n" + text
}

type signalWatch struct {
	stop chan os.Signal
	hup  chan os.Signal
	lost atomic.Bool
	done chan struct{}
}

func watchSignals(cancel, quit func()) *signalWatch {
	w := &signalWatch{
		stop: make(chan os.Signal, 1),
		hup:  make(chan os.Signal, 1),
		done: make(chan struct{}),
	}
	signal.Notify(w.stop, syscall.SIGINT, syscall.SIGTERM)
	notifyHangup(w.hup)
	go func() {
		for {
			select {
			case <-w.stop:
				cancel()
			case <-w.hup:
				w.lost.Store(true)
			case <-w.done:
				return
			}
			go quit()
		}
	}()
	return w
}

func (w *signalWatch) hungUp() bool { return w.lost.Load() }

func (w *signalWatch) catchStop() { notifyStop(w.hup) }

func (w *signalWatch) releaseInterrupts() { signal.Stop(w.stop) }

func (w *signalWatch) close() {
	signal.Stop(w.stop)
	signal.Stop(w.hup)
	close(w.done)
}
