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

// loadChildren loads the subagent sessions of parentID for display. A failure
// is logged and treated as no children, so resume still works.
func loadChildren(home, cwd, parentID string) []*session.Session {
	children, err := session.LoadChildren(home, cwd, parentID)
	if err != nil {
		slog.Warn("resume: failed to load subagent sessions", "parent", parentID, "err", err)
		return nil
	}
	return children
}

// closeWriter flushes and closes w at shutdown and reports a write or close
// error on stderr. The input loop reports a failure during a run; one after the
// last run, or in a one-shot headless run, is only seen here.
func closeWriter(w *session.Writer, stderr io.Writer) {
	err := w.Close()
	if werr := w.Err(); werr != nil {
		err = werr
	}
	if err != nil {
		slog.Error("session write failed", "err", err)
		_, _ = fmt.Fprintf(stderr, "gohome: session not saved: %v\n", err)
	}
}

// errSessionInUse means another gohome process holds the session lock.
// inUseError puts the session ID before its text.
var errSessionInUse = errors.New("is open in another gohome process")

// inUseError is errSessionInUse for the session file at path, with what the
// lock file says about the process that holds the lock, and how to watch it
// when it runs in the background. The pid is 0 when it could not be read.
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

// lockSession takes the lock of the session file at path for this process.
// The error is errSessionInUse when another process holds it.
func lockSession(path string) (*session.Lock, error) {
	l, err := session.TryLock(path, session.LockInfo{PID: os.Getpid(), Mode: session.LockForeground})
	if errors.Is(err, session.ErrLocked) {
		info, _, _ := session.ReadLock(path)
		return nil, inUseError(path, info)
	}
	return l, lockFailure(path, err)
}

// lockFailure adds the folder and what to do to session.ErrNoLocks, for the
// session file at path. Any other err is returned as it is.
func lockFailure(path string, err error) error {
	if !errors.Is(err, session.ErrNoLocks) {
		return err
	}
	return fmt.Errorf("%w on the file system of %s, and gohome needs them; put ~/.gohome on a local disk", err, filepath.Dir(path))
}

// loadLocked takes the lock of the saved session at path and loads it, in this
// order, so that no other process can change the loaded session.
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

// createdFiles lists the session files this process created. On exit, the
// blank ones are removed. Files from other instances are not touched.
type createdFiles struct {
	mu    sync.Mutex
	paths []string
}

// add records path as created by this process.
func (c *createdFiles) add(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paths = append(c.paths, path)
}

// removeBlank deletes the recorded files that have no user message. held is
// the lock of the current session. A file that another process has open by now
// is kept.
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

// resumeSession makes the saved session of listing l, chosen in the /resume
// browser of (home, cwd), the active one and returns it with its subagent
// sessions. During a run the swap is queued (ADR-017).
func resumeSession(state *agent.SessionState, home, cwd string, l session.Listing) (*session.Session, []*session.Session, error) {
	if l.ID == state.Session().ID {
		return nil, nil, fmt.Errorf("session %s is already open here", l.ID)
	}
	loaded, lock, err := loadLocked(l.Path)
	if err != nil {
		return nil, nil, err
	}
	// Swap takes over the lock, also when it fails.
	if err := state.Swap("resume "+l.ID, agent.SwapTarget{Session: loaded, Path: l.Path, Lock: lock}); err != nil {
		return nil, nil, err
	}
	return loaded, loadChildren(home, cwd, loaded.ID), nil
}

// newSession makes a new, empty session the active one (/new) and returns
// its ID. The file is recorded in created. During a run the swap is queued
// (ADR-017).
func newSession(state *agent.SessionState, home, cwd string, created *createdFiles) (string, error) {
	id := session.NewID()
	ms := state.ModelSettings()
	newSess, path := session.Create(home, id, cwd, ms.Name, ms.ConfigName)
	lock, err := lockSession(path)
	if err != nil {
		return "", err
	}
	// A queued swap creates the session file later, or never if it fails.
	// removeBlank then only removes the lock file.
	created.add(path)
	if err := state.Swap("new "+id, agent.SwapTarget{Session: newSess, Path: path, New: true, Lock: lock}); err != nil {
		return "", err
	}
	return id, nil
}
