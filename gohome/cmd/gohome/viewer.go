package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

// runWatch watches a session that another process runs in the background. It
// only reads: it never writes the session file or takes its lock.
type runWatch struct {
	home, cwd string
	path      string // the session file
	id        string
	interrupt func(pid int) error // sends SIGINT

	// What the last good status was made from. The files are loaded again
	// only when one of these changed.
	info  session.LockInfo
	live  bool
	stamp session.FilesStamp
	last  tui.ViewerStatus

	// model and modelConfig are what the session ran on at the last load.
	model, modelConfig string
}

func newRunWatch(home, cwd, path string) *runWatch {
	return &runWatch{home: home, cwd: cwd, path: path, id: session.IDOf(path), interrupt: interruptProcess}
}

// status reports what the run does now. After an error nothing is recorded, so
// the next call reports the same changes. An error is only for a run that goes
// on. When it has ended and its files cannot be read, there is nothing to wait
// for: the take-over then reports why.
func (w *runWatch) status() (tui.ViewerStatus, error) {
	// The lock comes first. If the run ends while the files are read, the next
	// call sees the free lock and loads them again.
	info, live, err := session.ReadLock(w.path)
	if err != nil {
		return tui.ViewerStatus{}, fmt.Errorf("session lock: %w", err)
	}
	st, err := w.read(info, live)
	if err != nil && (!live || info.Mode != session.LockBackground) {
		return tui.ViewerStatus{State: tui.ViewerLost, TakeOver: true}, nil
	}
	return st, err
}

// read returns the status for a lock that status has just read.
func (w *runWatch) read(info session.LockInfo, live bool) (tui.ViewerStatus, error) {
	// Before the files are loaded: a write during the load is then a change
	// for the next call.
	stamp, err := session.StampFiles(w.path)
	if err != nil {
		return tui.ViewerStatus{}, err
	}
	st := w.last
	st.Changed = st.State == "" || info != w.info || live != w.live || stamp != w.stamp
	if st.Changed {
		if st, err = w.load(info, live); err != nil {
			return tui.ViewerStatus{}, err
		}
	}
	st.LastActivity = stamp.Newest
	w.info, w.live, w.stamp, w.last = info, live, stamp, st
	return st, nil
}

// load reads the session and its subagents. info and live are the lock.
func (w *runWatch) load(info session.LockInfo, live bool) (tui.ViewerStatus, error) {
	var sess *session.Session
	var children []*session.Session
	var err error
	if live {
		if sess, err = session.LoadLive(w.path); err == nil {
			children, err = session.LoadChildrenLive(w.home, w.cwd, sess)
		}
	} else if sess, err = session.Load(w.path); err == nil {
		children = loadChildren(w.home, w.cwd, sess.ID)
	}
	if err != nil {
		return tui.ViewerStatus{}, err
	}
	w.model, w.modelConfig = sess.Model, sess.ModelConfig

	background := live && info.Mode == session.LockBackground
	st := tui.ViewerStatus{
		PID:      info.PID,
		Policy:   info.Policy,
		Changed:  true,
		History:  sess.History,
		Children: children,
		Usage:    sess.LastUsage,
		TakeOver: !background,
	}
	parked := parkedCall(sess, children)
	switch {
	case live && !background:
		// Another process took the session over, so this run has ended.
		st.State = tui.ViewerFinished
	case parked != nil:
		st.State = tui.ViewerParked
		st.ParkedCall = tui.CallSummary(parked.ToolName, parked.InputJSON)
	case live:
		st.State = tui.ViewerRunning
	case sess.Ended && sess.Parked == nil:
		st.State = tui.ViewerFinished
	default:
		st.State = tui.ViewerLost
	}
	return st, nil
}

// parkedCall returns the tool call that waits for the user in sess or in the
// subagent it parked with, or nil. A resumed subagent goes on before anything
// is written to the file of its parent, so sess.Parked alone does not say that
// the run waits.
func parkedCall(sess *session.Session, children []*session.Session) *common.Block {
	if sess.Parked == nil {
		return nil
	}
	if id := sess.Parked.ChildID; id != "" {
		for _, child := range children {
			if child.ID == id {
				return parkedCall(child, nil)
			}
		}
		return nil
	}
	for i := len(sess.History) - 1; i >= 0; i-- {
		for j, b := range sess.History[i].Content {
			if b.Kind == common.BlockToolUse && b.ToolUseID == sess.Parked.ToolUseID {
				return &sess.History[i].Content[j]
			}
		}
	}
	return nil
}

// stop asks the background process to cancel its run and exit. The lock is
// read again, because the run can have ended since the last status, and its pid
// can belong to another process by now.
func (w *runWatch) stop() error {
	info, live, err := session.ReadLock(w.path)
	switch {
	case err != nil:
		return fmt.Errorf("session lock: %w", err)
	case !live:
		return nil // the next status says how it ended
	case info.Mode != session.LockBackground:
		return inUseError(w.path, info)
	case info.PID <= 0: // kill would signal a group of processes
		return fmt.Errorf("the session lock has no valid pid (%d)", info.PID)
	}
	return w.interrupt(info.PID)
}

// interruptProcess sends SIGINT to pid. A process that has ended is not an
// error.
func interruptProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := p.Signal(syscall.SIGINT); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// quitMessage is printed when the user leaves the viewer.
func (w *runWatch) quitMessage() string {
	if info, live, _ := session.ReadLock(w.path); live && info.Mode != session.LockForeground {
		return "The run goes on in the background. Watch it again with: gohome --session " + w.id
	}
	return "The run has parked or ended. Open the session again with: gohome --session " + w.id
}

// runViewer shows the session of a.viewer read-only until its run parks or
// ends, or the user quits. takeOver is true in the first case: this process
// should then open the session. Otherwise code is the exit code.
func runViewer(a *app) (takeOver bool, code int) {
	w := newRunWatch(a.home, a.cwd, a.viewer.Path)
	first, err := w.status()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gohome: cannot watch session %s: %v\n", w.id, err)
		return false, exitError
	}
	if first.TakeOver {
		return true, exitOK
	}

	m := tui.New(nil, w.id)
	m.SetSettings(a.settings)
	m.SetTheme(a.settings.Theme)
	m.SetActiveModel(w.modelConfig, w.model, a.settings.ModelConfig[w.modelConfig].ContextWindow)
	m.SetGitBranch(gitBranch(a.cwd))
	m.SetCWD(a.cwd)
	m.SetHomeDir(a.userHome)
	// Init returns the command that StartViewer returns.
	_ = m.StartViewer(w.id, tui.ViewerCallbacks{Poll: w.status, Stop: w.stop}, first)

	slog.Info("watching a background run", "id", w.id, "pid", first.PID)
	p := tea.NewProgram(m)
	// A signal or a lost terminal ends only the viewer.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigs := watchSignals(cancel, p.Quit)
	_, runErr := p.Run()
	sigs.close()
	if runErr != nil {
		slog.Error("viewer error", "err", runErr)
	}
	// Bubble Tea sees a SIGINT too, and can end the program first.
	signalled := ctx.Err() != nil || sigs.hungUp() || errors.Is(runErr, tea.ErrInterrupted)
	switch {
	case signalled || terminalLost(runErr): // only the viewer ends
	case m.ViewerTakeOver():
		return true, exitOK
	case runErr != nil: // for example, there is no terminal
		fmt.Fprintf(os.Stderr, "gohome: %v\n", runErr)
		return false, exitError
	}
	fmt.Println(w.quitMessage())
	return false, exitOK
}
