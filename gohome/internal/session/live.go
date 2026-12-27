package session

import (
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func LoadLive(path string) (*Session, error) { return load(path, true) }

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

func openTurn(msgs []common.Message) int {
	for i := len(msgs) - 1; i >= 0 && msgs[i].Role != common.RoleUser; i-- {
		if msgs[i].Role == common.RoleAssistant {
			return i
		}
	}
	return len(msgs)
}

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

type FilesStamp struct {
	Newest time.Time
	size   int64
	files  int
}

func StampFiles(path string) (FilesStamp, error) {
	info, err := os.Stat(path)
	if err != nil {
		return FilesStamp{}, err
	}
	s := FilesStamp{Newest: info.ModTime(), size: info.Size(), files: 1}
	children, err := childFiles(path)
	if err != nil {
		return FilesStamp{}, err
	}
	for _, entry := range children {
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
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

func childFiles(path string) (map[string]os.DirEntry, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	parent := IDOf(path)
	children := make(map[string]os.DirEntry)
	for _, entry := range entries {
		if id, ok := fileSessionID(entry.Name()); ok && isChildOf(id, parent) {
			children[id] = entry
		}
	}
	return children, nil
}

func SubagentIDs(path string) ([]string, error) {
	children, err := childFiles(path)
	return slices.Sorted(maps.Keys(children)), err
}
