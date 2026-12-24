package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// Listing holds metadata about a previously persisted session.
type Listing struct {
	Path       string    `json:"path"`
	ID         string    `json:"id"`
	StartedAt  time.Time `json:"startedAt"`
	LastActive time.Time `json:"lastActive"`
	Title      string    `json:"title"`
	Depth      int       `json:"depth"`
	ParentID   string    `json:"parentId"`
	Live       bool      `json:"live"` // a gohome process holds the session lock; set by List and ListAll
	CWD        string    `json:"cwd"`
	Parked     bool      `json:"parked"`             // a hint; set only by ListAll
	LockMode   LockMode  `json:"lockMode,omitempty"` // only when Live
}

// List returns the top-level persisted sessions stored under home for the
// given cwd. Subagent sessions (Depth > 0) are skipped; see ListChildren.
// Sessions are sorted by StartedAt descending (most recent first).
// If the sessions directory does not exist, an empty slice is returned with no error.
func List(home, cwd string) ([]Listing, error) {
	listings, err := listTop(home, cwd, func(string) bool { return true })
	for i := range listings {
		listings[i].setLock()
	}
	return listings, err
}

// setLock sets Live and LockMode from the session lock.
func (l *Listing) setLock() {
	info, live, _ := ReadLock(l.Path)
	l.Live, l.LockMode = live, ""
	if live {
		l.LockMode = info.Mode
	}
}

// Find returns the file of the top-level session of cwd with the ID id, or
// with the file name id without ".jsonl" (<YYYY-MM-DD>-<ID>), or "" when there
// is none. It opens only files with a matching name.
func Find(home, cwd, id string) (string, error) {
	listings, err := listTop(home, cwd, func(fileID string) bool {
		return fileID == id || strings.HasSuffix(id, "-"+fileID)
	})
	for _, l := range listings {
		if l.ID == id || strings.TrimSuffix(filepath.Base(l.Path), ".jsonl") == id {
			return l.Path, nil
		}
	}
	return "", err
}

// listTop returns the top-level sessions of cwd whose ID passes keep, newest
// first. Live is not set.
func listTop(home, cwd string, keep func(id string) bool) ([]Listing, error) {
	return listDirTop(projectDir(home, cwd), keep)
}

// projectDir is the folder that holds the session files of cwd.
func projectDir(home, cwd string) string {
	return filepath.Join(home, "sessions", projectSlug(cwd))
}

// listDirTop is listTop for the project folder dir.
func listDirTop(dir string, keep func(id string) bool) ([]Listing, error) {
	// Child IDs hold "-sub-"; top-level IDs never hold a "-". Skipping them
	// by name avoids opening every subagent file.
	all, err := listDir(slog.Default(), dir, func(id string) bool {
		return !strings.Contains(id, "-sub-") && keep(id)
	})
	if err != nil {
		return nil, err
	}
	var listings []Listing
	for _, l := range all {
		if l.Depth == 0 {
			listings = append(listings, l)
		}
	}
	sort.SliceStable(listings, func(i, j int) bool {
		return listings[i].StartedAt.After(listings[j].StartedAt)
	})
	return listings, nil
}

// ListChildren returns the subagent sessions whose ParentID is parentID,
// sorted by StartedAt ascending (the order they were spawned).
func ListChildren(home, cwd, parentID string) ([]Listing, error) {
	return listChildren(slog.Default(), home, cwd, parentID)
}

func listChildren(logger *slog.Logger, home, cwd, parentID string) ([]Listing, error) {
	all, err := listAll(logger, home, cwd, func(id string) bool {
		return isChildOf(id, parentID)
	})
	if err != nil {
		return nil, err
	}
	var children []Listing
	for _, l := range all {
		if l.Depth > 0 && l.ParentID == parentID {
			children = append(children, l)
		}
	}
	sort.SliceStable(children, func(i, j int) bool {
		return children[i].StartedAt.Before(children[j].StartedAt)
	})
	return children, nil
}

// LoadChildren loads every subagent session of parentID, in spawn order.
// Files that fail to load are skipped with a warning.
func LoadChildren(home, cwd, parentID string) ([]*Session, error) {
	return loadChildren(slog.Default(), home, cwd, parentID, Load)
}

// loadChildren is LoadChildren with the logger for skipped files and the
// function that loads one file.
func loadChildren(logger *slog.Logger, home, cwd, parentID string, load func(path string) (*Session, error)) ([]*Session, error) {
	listings, err := listChildren(logger, home, cwd, parentID)
	if err != nil {
		return nil, err
	}
	var children []*Session
	for _, l := range listings {
		child, err := load(l.Path)
		if err != nil {
			logger.Warn("session: skipping unloadable subagent session", "path", l.Path, "err", err)
			continue
		}
		children = append(children, child)
	}
	return children, nil
}

// listAll is listDir for the project folder of cwd under home.
func listAll(logger *slog.Logger, home, cwd string, keep func(id string) bool) ([]Listing, error) {
	return listDir(logger, projectDir(home, cwd), keep)
}

// listDir parses the session files in the project folder dir whose ID (taken
// from the file name) passes keep, unsorted. Skipped files are logged to logger.
func listDir(logger *slog.Logger, dir string, keep func(id string) bool) ([]Listing, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var listings []Listing
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		id, ok := fileSessionID(entry.Name())
		if !ok || !keep(id) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		listing, err := parseListing(path)
		if err != nil {
			// Skip unreadable/malformed files rather than failing the list.
			logger.Warn("session: skipping unreadable file", "path", path, "err", err)
			continue
		}
		// The writer appends every event, so the file's modification time
		// is the time of the last event.
		if info, err := entry.Info(); err == nil {
			listing.LastActive = info.ModTime().UTC()
		}
		listings = append(listings, listing)
	}
	return listings, nil
}

// fileSessionID returns the session ID in a session file name of the form
// "<YYYY-MM-DD>-<id>.jsonl" (see SessionPath). It reports false for other
// names.
func fileSessionID(name string) (string, bool) {
	const datePrefix = len("2006-01-02-")
	base, ok := strings.CutSuffix(name, ".jsonl")
	if !ok || len(base) <= datePrefix || base[datePrefix-1] != '-' {
		return "", false
	}
	return base[datePrefix:], true
}

// isChildOf reports whether id is "<parentID>-sub-N", the ID of a direct
// subagent of parentID (see Session.NextSubagentID). Grandchildren, whose IDs
// add another "-sub-M", do not match.
func isChildOf(id, parentID string) bool {
	n, ok := strings.CutPrefix(id, parentID+"-sub-")
	if !ok || n == "" {
		return false
	}
	for _, c := range n {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// parseListing reads the JSONL file at path to build a Listing. LastActive is
// set by the caller.
func parseListing(path string) (Listing, error) {
	f, err := os.Open(path)
	if err != nil {
		return Listing{}, err
	}
	defer func() { _ = f.Close() }()
	return listingReader(f, path)
}

// listingReader builds a Listing from JSONL in r. session_start gives the
// metadata and the first user_message the title. Reading stops once both are
// found, which is usually within the first few lines.
func listingReader(r io.Reader, path string) (Listing, error) {
	var listing Listing
	listing.Path = path

	foundTitle := false

	err := forEachLine(r, func(raw []byte) bool {
		var envelope struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return true
		}

		switch envelope.Type {
		case "session_start":
			var ev SessionStart
			if err := json.Unmarshal(raw, &ev); err == nil {
				listing.ID = ev.ID
				listing.CWD = ev.CWD
				listing.Depth = ev.Depth
				listing.ParentID = ev.ParentID
				listing.StartedAt = ev.StartedAt
			}

		case "user_message":
			if !foundTitle {
				var ev UserMessage
				if err := json.Unmarshal(raw, &ev); err == nil {
					for _, blk := range ev.Content {
						if blk.Kind == common.BlockText && blk.Text != "" {
							listing.Title = truncate(blk.Text, 60)
							foundTitle = true
							break
						}
					}
				}
			}
		}
		return listing.ID == "" || !foundTitle
	})
	if err != nil {
		return Listing{}, err
	}

	if listing.ID == "" {
		return Listing{}, fmt.Errorf("no session_start found in %s", path)
	}
	if listing.StartedAt.IsZero() {
		return Listing{}, fmt.Errorf("session_start has no startedAt in %s (file from an older gohome version)", path)
	}
	return listing, nil
}

// IsBlank reports whether the JSONL file at path contains no user_message events.
func IsBlank(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	return blankReader(f)
}

// blankReader reports whether r contains no user_message events. It stops
// reading at the first one.
func blankReader(r io.Reader) (bool, error) {
	blank := true
	err := forEachLine(r, func(raw []byte) bool {
		var envelope struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return true
		}
		if envelope.Type == "user_message" {
			blank = false
		}
		return blank
	})
	if err != nil {
		return false, err
	}
	return blank, nil
}

// RemoveIfBlank removes the files of the session at path (see Remove) if it
// has no user_message events. It reports whether they were removed. A missing
// session file, or a session another process holds, is not an error.
//
// held is a lock the caller has. When it is the lock of this session it is
// used, and released if the files are removed. Otherwise (nil, or the lock of
// another session) the lock is taken here.
func RemoveIfBlank(path string, held *Lock) (bool, error) {
	l := held
	if !held.holds(path) {
		var err error
		l, err = lockForRemove(path)
		if errors.Is(err, ErrLocked) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		defer l.ReleaseOrLog()
	}
	blank, err := IsBlank(path)
	if errors.Is(err, os.ErrNotExist) {
		l.releaseAndRemove()
		return false, nil
	}
	if err != nil || !blank {
		return false, err
	}
	if err := removeFiles(path, l); err != nil {
		return false, err
	}
	return true, nil
}

// Remove removes the session JSONL file at path, its image folder (ADR-022)
// and its lock file. A missing image folder is not an error. It takes the
// session lock first: when another process holds it, nothing is removed and
// the error matches ErrLocked.
func Remove(path string) error {
	l, err := lockForRemove(path)
	if err != nil {
		return err
	}
	defer l.ReleaseOrLog()
	return removeFiles(path, l)
}

func lockForRemove(path string) (*Lock, error) {
	return TryLock(path, LockInfo{PID: os.Getpid(), Mode: LockForeground})
}

// removeFiles removes the files of the session at path. l is its held lock.
// It is released when the session file is gone, and stays held when the
// session file cannot be removed.
func removeFiles(path string, l *Lock) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Also when the session file is already gone, which is still an error.
	err = errors.Join(err, os.RemoveAll(ImageDirFor(path)))
	l.releaseAndRemove()
	return err
}

// truncate returns s truncated to at most n runes.
func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}
