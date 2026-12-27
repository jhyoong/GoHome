package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func loadChildren(home, cwd, parentID string) []*session.Session {
	children, err := session.LoadChildren(home, cwd, parentID)
	if err != nil {
		slog.Warn("resume: failed to load subagent sessions", "parent", parentID, "err", err)
		return nil
	}
	return children
}

func closeWriter(w *session.Writer, stderr io.Writer) {
	if err := w.Close(); err != nil {
		slog.Error("session write failed", "err", err)
		_, _ = fmt.Fprintf(stderr, "gohome: session not saved: %v\n", err)
	}
}

var errSessionInUse = errors.New("is open in another gohome process")

func inUseError(path string, info session.LockInfo) error {
	id := session.IDOf(path)
	err := fmt.Errorf("session %s %w", id, errSessionInUse)
	switch {
	case info.PID == 0:
		return err
	case info.Mode == session.LockBackground:
		return fmt.Errorf("%w (pid %d, running in the background); watch it with: gohome --session %s", err, info.PID, id)
	default:
		return fmt.Errorf("%w (pid %d)", err, info.PID)
	}
}

func lockSession(path string) (*session.Lock, error) {
	l, err := session.TryLock(path, session.LockInfo{PID: os.Getpid(), Mode: session.LockForeground})
	if errors.Is(err, session.ErrLocked) {
		info, _, _ := session.ReadLock(path)
		return nil, inUseError(path, info)
	}
	return l, lockFailure(path, err)
}

func lockFailure(path string, err error) error {
	if !errors.Is(err, session.ErrNoLocks) {
		return err
	}
	return fmt.Errorf("%w on the file system of %s, and gohome needs them; put ~/.gohome on a local disk", err, filepath.Dir(path))
}

func loadLocked(path string) (*session.Session, *session.Lock, error) {
	lock, err := lockSession(path)
	if err != nil {
		return nil, nil, err
	}
	sess, err := session.Load(path)
	if err != nil {
		lock.ReleaseOrLog()
		return nil, nil, err
	}
	return sess, lock, nil
}

type createdFiles struct {
	mu    sync.Mutex
	paths []string
}

func (c *createdFiles) add(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paths = append(c.paths, path)
}

func (c *createdFiles) removeBlank(held *session.Lock) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, path := range c.paths {
		if removed, err := session.RemoveIfBlank(path, held); err != nil {
			slog.Warn("blank session cleanup failed", "path", path, "err", err)
		} else if removed {
			slog.Info("removed blank session", "path", path)
		}
	}
}

func resumeSession(state *agent.SessionState, home, cwd string, l session.Listing) (*session.Session, []*session.Session, error) {
	if l.ID == state.Session().ID {
		return nil, nil, fmt.Errorf("session %s is already open here", l.ID)
	}
	loaded, lock, err := loadLocked(l.Path)
	if err != nil {
		return nil, nil, err
	}
	if err := state.Swap(agent.SwapTarget{Session: loaded, Path: l.Path, Lock: lock}); err != nil {
		return nil, nil, err
	}
	return loaded, loadChildren(home, cwd, loaded.ID), nil
}

func reportUnsaved(state *agent.SessionState, notice func(string)) (afterSwap func()) {
	id, old := state.Session().ID, state.Writer()
	return func() {
		if state.Writer() == old {
			return
		}
		if err := old.TakeErr(); err != nil {
			slog.Error("session write failed", "session", id, "err", err)
			notice(fmt.Sprintf("session %s not saved: %v", id, err))
		}
	}
}

func newSession(state *agent.SessionState, home, cwd string, created *createdFiles) (string, error) {
	id := session.NewID()
	ms := state.ModelSettings()
	newSess, path := session.Create(home, id, cwd, ms.Name, ms.ConfigName)
	lock, err := lockSession(path)
	if err != nil {
		return "", err
	}
	created.add(path)
	if err := state.Swap(agent.SwapTarget{Session: newSess, Path: path, New: true, Lock: lock}); err != nil {
		return "", err
	}
	return id, nil
}
