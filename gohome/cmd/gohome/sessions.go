package main

import (
	"fmt"
	"io"
	"log/slog"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// pickResume finds the most-recent session for (home, cwd) and loads it.
// Returns nil session when no sessions exist (caller should start fresh).
// The returned path is the JSONL file path so the caller can open the writer
// in append mode to the same file.
func pickResume(home, cwd string) (*session.Session, string, error) {
	listings, err := session.List(home, cwd)
	if err != nil {
		return nil, "", fmt.Errorf("pickResume: list: %w", err)
	}
	if len(listings) == 0 {
		return nil, "", nil
	}
	// List returns sorted descending by StartedAt; index 0 is most recent.
	listing := listings[0]
	sess, err := session.Load(listing.Path)
	if err != nil {
		return nil, "", fmt.Errorf("pickResume: load %s: %w", listing.Path, err)
	}
	return sess, listing.Path, nil
}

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
// error on stderr. The input loop checks Err before the write queue drains,
// so a failure on the last turn is only seen here.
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

// removeBlank deletes the recorded files that have no user message.
func (c *createdFiles) removeBlank() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, path := range c.paths {
		if removed, err := session.RemoveIfBlank(path); err != nil {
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
	loaded, err := session.Load(l.Path)
	if err != nil {
		return nil, nil, err
	}
	if err := state.Swap("resume "+l.ID, agent.SwapTarget{Session: loaded, Path: l.Path}); err != nil {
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
	if err := state.Swap("new "+id, agent.SwapTarget{Session: newSess, Path: path, New: true}); err != nil {
		return "", err
	}
	// A queued swap creates the file later, or never if it fails;
	// removeBlank skips a path with no file.
	created.add(path)
	return id, nil
}
