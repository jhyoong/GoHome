package main

import (
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"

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

// switchWriter opens the writer at path, then ends and closes old. If the
// open fails, old stays open so the current session keeps being saved.
func switchWriter(old *session.Writer, path string) (*session.Writer, error) {
	w, err := session.OpenWriter(path)
	if err != nil {
		return nil, fmt.Errorf("open writer: %w", err)
	}
	old.Emit(session.SessionEnd{Reason: "switch"})
	_ = old.Close()
	return w, nil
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

// resumeSession makes the saved session id of (home, cwd) the active one
// (/resume) and returns it with its subagent sessions. During a run the swap
// is queued (ADR-017).
func resumeSession(state *agent.SessionState, home, cwd, id string) (*session.Session, []*session.Session, error) {
	listings, err := session.List(home, cwd)
	if err != nil {
		return nil, nil, err
	}
	var path string
	if i := slices.IndexFunc(listings, func(l session.Listing) bool { return l.ID == id }); i >= 0 {
		path = listings[i].Path
	}
	if path == "" {
		return nil, nil, fmt.Errorf("session %q not found", id)
	}
	loaded, err := session.Load(path)
	if err != nil {
		return nil, nil, err
	}

	err = state.Swap("resume "+id, func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
		newWriter, err := switchWriter(oldWriter, path)
		if err != nil {
			return nil, nil, err
		}
		return loaded, newWriter, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return loaded, loadChildren(home, cwd, loaded.ID), nil
}

// newSession makes a new, empty session the active one (/new) and returns
// its ID. The file is recorded in created. During a run the swap is queued
// (ADR-017).
func newSession(state *agent.SessionState, home, cwd string, created *createdFiles) (string, error) {
	id := session.NewID()
	// Read the model before Swap: the swap function must not call state.
	ms := state.ModelSettings()
	currentModel, currentCfg := ms.Name, ms.ConfigName
	newSess := session.NewSession(id, cwd, currentModel, currentCfg)
	path := session.SessionPath(home, cwd, id, time.Now().UTC())

	err := state.Swap("new "+id, func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
		newWriter, err := switchWriter(oldWriter, path)
		if err != nil {
			return nil, nil, err
		}
		created.add(path)
		newWriter.Emit(session.SessionStart{
			ID:          newSess.ID,
			CWD:         cwd,
			Model:       currentModel,
			ModelConfig: currentCfg,
			StartedAt:   newSess.StartedAt,
		})
		return newSess, newWriter, nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
