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
	"strconv"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type Listing struct {
	Path       string    `json:"path"`
	ID         string    `json:"id"`
	StartedAt  time.Time `json:"startedAt"`
	LastActive time.Time `json:"lastActive"`
	Title      string    `json:"title"`
	Depth      int       `json:"depth"`
	ParentID   string    `json:"parentId"`
	Live       bool      `json:"live"`
	CWD        string    `json:"cwd"`
	Parked     bool      `json:"parked"`
	LockMode   LockMode  `json:"lockMode,omitempty"`
}

func List(home, cwd string) ([]Listing, error) {
	listings, err := listDirTop(projectDir(home, cwd), nil)
	for i := range listings {
		listings[i].setLock()
	}
	return listings, err
}

func (l *Listing) setLock() {
	info, live, _ := ReadLock(l.Path)
	l.Live, l.LockMode = live, ""
	if live {
		l.LockMode = info.Mode
	}
}

func Find(home, cwd, id string) (string, error) {
	listings, err := listDirTop(projectDir(home, cwd), func(fileID string) bool {
		return fileID == id || strings.HasSuffix(id, "-"+fileID)
	})
	for _, l := range listings {
		if l.ID == id || strings.TrimSuffix(filepath.Base(l.Path), ".jsonl") == id {
			return l.Path, nil
		}
	}
	return "", err
}

func projectDir(home, cwd string) string {
	return filepath.Join(home, "sessions", projectSlug(cwd))
}

func listDirTop(dir string, keep func(id string) bool) ([]Listing, error) {
	all, err := listDir(slog.Default(), dir, func(id string) bool {
		return !strings.Contains(id, "-sub-") && (keep == nil || keep(id))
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

func ListChildren(home, cwd, parentID string) ([]Listing, error) {
	return listChildren(slog.Default(), home, cwd, parentID)
}

func listChildren(logger *slog.Logger, home, cwd, parentID string) ([]Listing, error) {
	all, err := listDir(logger, projectDir(home, cwd), func(id string) bool {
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

func LoadChildren(home, cwd, parentID string) ([]*Session, error) {
	return loadChildren(slog.Default(), home, cwd, parentID, Load)
}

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
			logger.Warn("session: skipping unreadable file", "path", path, "err", err)
			continue
		}
		if info, err := entry.Info(); err == nil {
			listing.LastActive = info.ModTime().UTC()
		}
		listings = append(listings, listing)
	}
	return listings, nil
}

func fileSessionID(name string) (string, bool) {
	const datePrefix = len("2006-01-02-")
	base, ok := strings.CutSuffix(name, ".jsonl")
	if !ok || len(base) <= datePrefix || base[datePrefix-1] != '-' {
		return "", false
	}
	return base[datePrefix:], true
}

func isChildOf(id, parentID string) bool {
	_, ok := subagentNumber(id, parentID)
	return ok
}

func subagentNumber(id, parentID string) (int, bool) {
	rest, ok := strings.CutPrefix(id, parentID+"-sub-")
	n, err := strconv.ParseUint(rest, 10, 31)
	return int(n), ok && err == nil
}

func parseListing(path string) (Listing, error) {
	f, err := os.Open(path)
	if err != nil {
		return Listing{}, err
	}
	defer func() { _ = f.Close() }()
	return listingReader(f, path)
}

func listingReader(r io.Reader, path string) (Listing, error) {
	listing := Listing{Path: path}
	err := forEachLine(r, func(raw []byte) bool {
		typ, _ := lineType(raw)
		switch typ {
		case eventSessionStart:
			var ev SessionStart
			if json.Unmarshal(raw, &ev) == nil {
				listing.ID = ev.ID
				listing.CWD = ev.CWD
				listing.Depth = ev.Depth
				listing.ParentID = ev.ParentID
				listing.StartedAt = ev.StartedAt
			}
		case eventUserMessage:
			var ev UserMessage
			if listing.Title == "" && json.Unmarshal(raw, &ev) == nil {
				listing.Title = titleOf(ev.Content)
			}
		}
		return listing.ID == "" || listing.Title == ""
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

func lineType(raw []byte) (string, error) {
	var envelope struct {
		Type string `json:"type"`
	}
	err := json.Unmarshal(raw, &envelope)
	return envelope.Type, err
}

func titleOf(content []common.Block) string {
	for _, blk := range content {
		if blk.Kind == common.BlockText && blk.Text != "" {
			return truncate(blk.Text, 60)
		}
	}
	return ""
}

func IsBlankLive(path string) (bool, error) { return isBlank(path, true) }

func isBlank(path string, live bool) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	return blankReader(f, live)
}

func blankReader(r io.Reader, live bool) (bool, error) {
	blank, damaged := true, false
	err := forEachLine(r, func(raw []byte) bool {
		if damaged {
			blank = false
			return false
		}
		typ, err := lineType(raw)
		damaged = err != nil
		blank = typ != eventUserMessage || damaged
		return blank
	})
	if err != nil {
		return false, err
	}
	return blank && (live || !damaged), nil
}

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
	blank, err := isBlank(path, false)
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

func removeFiles(path string, l *Lock) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err = errors.Join(err, os.RemoveAll(ImageDirFor(path)))
	l.releaseAndRemove()
	return err
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}
