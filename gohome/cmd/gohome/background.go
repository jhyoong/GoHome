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

// backgroundSupported is false on Windows, which has no background runs yet.
const backgroundSupported = runtime.GOOS != "windows"

var errNoBackground = errors.New("background runs are not supported on Windows yet")

// enterBackground sends the session to the background with policy p. It
// updates the lock, then sets the mode of the guard, then detaches fe, which
// takes over the queued messages and the sudo password the user already gave
// ("" when none). park becomes yolo while the guard is in yolo mode. It returns
// the policy in use. When the lock cannot be updated, nothing else changes.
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

// detach sets the mode of the guard for p, then detaches fe.
func detach(g *guard.Guard, fe *tui.Frontend, p tui.BackgroundPolicy, queued []agent.UserInput, sudoPassword string) {
	switch p {
	case tui.BackgroundAuto:
		g.SetAuto(true)
	case tui.BackgroundYolo:
		g.SetYolo(true)
	}
	fe.Detach(p, queued, sudoPassword)
}

// hangUp sends the session to the background after the terminal went away.
// There is no way back to the TUI, so a lock error is only logged.
func hangUp(g *guard.Guard, lock *session.Lock, fe *tui.Frontend, queued []agent.UserInput, sudoPassword string) {
	p, err := enterBackground(g, lock, fe, tui.BackgroundPark, queued, sudoPassword)
	if err != nil {
		slog.Error("going to the background", "err", err)
		detach(g, fe, p, queued, sudoPassword)
	}
	slog.Info("terminal lost, running in the background", "policy", p)
}

// terminalLost reports whether err, returned by the TUI program, means that
// the terminal went away. Reading from it can fail before SIGHUP is seen. An
// error that ended the program is a tea.ErrProgramKilled. A write error is
// not: the program goes on after it and returns it when the user quits.
func terminalLost(err error) bool {
	return backgroundSupported && errors.Is(err, tea.ErrProgramKilled) &&
		!errors.Is(err, tea.ErrInterrupted) && !errors.Is(err, tea.ErrProgramPanic)
}

// waitInBackground prints msg (set after a detach from the menu), lets go of
// the terminal and waits until the agent goroutine, tracked by wg, has ended.
// Nothing may write to the terminal after it has printed msg. logPath is the
// log file, or "". It returns the reason for session_end.
func waitInBackground(msg, logPath string, wg *sync.WaitGroup, state *agent.SessionState) string {
	if msg != "" {
		fmt.Println(msg)
	}
	if err := redirectStdio(logPath); err != nil {
		slog.Error("cannot let go of the terminal", "err", err)
	}
	wg.Wait()
	return endReason(state, "background_done")
}

// endReason returns the reason for session_end: parked when the session waits
// at a tool call, else reason. The session says it, not the frontend: a cancel
// can win after the frontend has parked.
func endReason(state *agent.SessionState, reason string) string {
	if state.Session().Parked != nil {
		return "parked"
	}
	return reason
}

// detachMessage is the text printed after a detach from the menu. logPath is
// "" when there is no log file.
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

// signalWatch handles the signals of the TUI process, from before the program
// starts until the session file is closed.
type signalWatch struct {
	stop chan os.Signal // SIGINT, SIGTERM
	hup  chan os.Signal // SIGHUP, and SIGTSTP in the background
	lost atomic.Bool
	done chan struct{}
}

// watchSignals starts the watch. Each SIGINT or SIGTERM calls cancel, also
// after the program has ended: that is how a background run is stopped. A
// SIGHUP is only recorded. All of them end the program with quit.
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
			// On its own goroutine: quit can wait for the update loop, and
			// the next signal must not wait for that.
			go quit()
		}
	}()
	return w
}

// hungUp reports whether the terminal sent a SIGHUP.
func (w *signalWatch) hungUp() bool { return w.lost.Load() }

// catchStop catches SIGTSTP from now on. The old terminal is usable again
// after a detach, and Ctrl+Z there would suspend the background run. The
// signals are caught, not ignored: an ignored signal stays ignored in every
// program the process starts.
func (w *signalWatch) catchStop() { notifyStop(w.hup) }

// releaseInterrupts gives SIGINT and SIGTERM their default action again, so
// Ctrl+C ends a shutdown that takes too long.
func (w *signalWatch) releaseInterrupts() { signal.Stop(w.stop) }

// close ends the watch.
func (w *signalWatch) close() {
	signal.Stop(w.stop)
	signal.Stop(w.hup)
	close(w.done)
}
