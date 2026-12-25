package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

type runWatch struct {
	home, cwd string
	path      string
	id        string
	interrupt func(pid int) error

	info  session.LockInfo
	live  bool
	stamp session.FilesStamp
	last  tui.ViewerStatus

	model, modelConfig string
}

func newRunWatch(home, cwd, path string) *runWatch {
	return &runWatch{home: home, cwd: cwd, path: path, id: session.IDOf(path), interrupt: interruptProcess}
}

func (w *runWatch) status() (tui.ViewerStatus, error) {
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

func (w *runWatch) read(info session.LockInfo, live bool) (tui.ViewerStatus, error) {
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
	parked := sess.ParkedCall(children)
	switch {
	case live && !background:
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

func (w *runWatch) stop() error {
	info, live, err := session.ReadLock(w.path)
	switch {
	case err != nil:
		return fmt.Errorf("session lock: %w", err)
	case !live:
		return nil
	case info.Mode != session.LockBackground:
		return inUseError(w.path, info)
	case info.Host != session.Hostname():
		return fmt.Errorf("the run is on another host or in another container (%s); stop it there with: kill -INT %d", info.Host, info.PID)
	case info.PID <= 0:
		return fmt.Errorf("the session lock has no valid pid (%d)", info.PID)
	}
	return w.interrupt(info.PID)
}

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

func (w *runWatch) quitMessage() string {
	if info, live, _ := session.ReadLock(w.path); live && info.Mode != session.LockForeground {
		return "The run goes on in the background. Watch it again with: gohome --session " + w.id
	}
	return "The run has parked or ended. Open the session again with: gohome --session " + w.id
}

func runViewer(a *app) (takeOver bool, code int) {
	w := newRunWatch(a.home, a.cwd, a.viewerPath)
	first, err := w.status()
	if err != nil {
		_, _ = fmt.Fprintf(errOut(), "gohome: cannot watch session %s: %v\n", w.id, err)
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
	m.StartViewer(w.id, tui.ViewerCallbacks{Poll: w.status, Stop: w.stop}, first)

	slog.Info("watching a background run", "id", w.id, "pid", first.PID)
	p := tea.NewProgram(m)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigs := watchSignals(cancel, p.Quit)
	_, runErr := p.Run()
	sigs.close()
	if runErr != nil {
		slog.Error("viewer error", "err", runErr)
	}
	signalled := ctx.Err() != nil || sigs.hungUp() || errors.Is(runErr, tea.ErrInterrupted)
	switch {
	case signalled || terminalLost(runErr):
	case m.ViewerTakeOver():
		return true, exitOK
	case runErr != nil:
		_, _ = fmt.Fprintf(errOut(), "gohome: %v\n", runErr)
		return false, exitError
	}
	fmt.Println(w.quitMessage())
	return false, exitOK
}
