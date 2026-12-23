package session

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// This file reads sessions that another process still writes, for display.

// LoadLive is Load for a session that another process still runs. The calls of
// the turn at work keep no result, because they can still get one. Older calls
// without a result are repaired as in Load. LoadLive and
// LoadChildrenLive log nothing: the caller loads the files again and again.
func LoadLive(path string) (*Session, error) { return load(path, true) }

// LoadChildrenLive is LoadChildren for a parent from LoadLive. Only the
// subagent of an open call of parent can still work. The others are repaired
// as in Load.
func LoadChildrenLive(home, cwd string, parent *Session) ([]*Session, error) {
	open := openCalls(parent.History)
	silent := slog.New(slog.DiscardHandler)
	return loadChildren(silent, home, cwd, parent.ID, func(path string) (*Session, error) {
		child, err := LoadLive(path)
		if err != nil {
			return nil, err
		}
		if n := len(child.ParentToolUseIDs); n == 0 || !open[child.ParentToolUseIDs[n-1]] {
			child.repair(silent)
		}
		return child, nil
	})
}

// openTurn returns the index of the last assistant message of msgs when only
// tool results come after it, and else len(msgs).
func openTurn(msgs []common.Message) int {
	for i := len(msgs) - 1; i >= 0 && msgs[i].Role != common.RoleUser; i-- {
		if msgs[i].Role == common.RoleAssistant {
			return i
		}
	}
	return len(msgs)
}

// openCalls returns the IDs of the calls in the open turn of msgs that have no
// result.
func openCalls(msgs []common.Message) map[string]bool {
	open := make(map[string]bool)
	for _, msg := range msgs[openTurn(msgs):] {
		for _, b := range msg.Content {
			switch b.Kind {
			case common.BlockToolUse:
				open[b.ToolUseID] = true
			case common.BlockToolResult:
				delete(open, b.ToolUseID)
			}
		}
	}
	return open
}

// FilesStamp changes when a session file or the file of one of its subagents
// is written, added or removed. Compare two with ==.
type FilesStamp struct {
	Newest time.Time // the newest modification time
	size   int64     // of all files
	files  int
}

// StampFiles returns the stamp of the session file at path and its subagent
// files. It opens none of them.
func StampFiles(path string) (FilesStamp, error) {
	info, err := os.Stat(path)
	if err != nil {
		return FilesStamp{}, err
	}
	s := FilesStamp{Newest: info.ModTime(), size: info.Size(), files: 1}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return FilesStamp{}, err
	}
	parent := IDOf(path)
	for _, entry := range entries {
		if id, ok := fileSessionID(entry.Name()); !ok || !isChildOf(id, parent) {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue // removed since ReadDir
		}
		if err != nil {
			return FilesStamp{}, err
		}
		s.size += info.Size()
		s.files++
		if info.ModTime().After(s.Newest) {
			s.Newest = info.ModTime()
		}
	}
	return s, nil
}
