// Package session stores sessions as JSONL.
package session

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func NewID() string {
	buf := make([]byte, 5)
	_, _ = rand.Read(buf)
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	return strings.ToLower(enc.EncodeToString(buf))
}

type Session struct {
	ID          string
	Depth       int
	ParentID    string
	Model       string
	ModelConfig string
	History     []common.Message
	StartedAt   time.Time

	LastUsage common.Usage
	EndReason string
	EndedAt   time.Time
	Ended     bool

	ParentToolUseID string

	ParentToolUseIDs []string

	Parked     *Parked
	mayHaveRun map[string]bool

	SystemPrompt string

	cwd       string
	dir       string
	imageDir  string
	mu        sync.RWMutex
	readFiles map[string]fileStamp

	subagents int
}

func NewSession(id, cwd, model, modelConfig string) *Session {
	return &Session{
		ID:          id,
		cwd:         cwd,
		Model:       model,
		ModelConfig: modelConfig,
		StartedAt:   time.Now().UTC(),
		readFiles:   make(map[string]fileStamp),
	}
}

func Create(home, id, cwd, model, modelConfig string) (*Session, string) {
	s := NewSession(id, cwd, model, modelConfig)
	path := SessionPath(home, cwd, id, s.StartedAt)
	s.SetImageDir(ImageDirFor(path))
	return s, path
}

func (s *Session) StartEvent() SessionStart {
	return SessionStart{
		ID:              s.ID,
		ParentID:        s.ParentID,
		ParentToolUseID: s.ParentToolUseID,
		CWD:             s.cwd,
		Model:           s.Model,
		ModelConfig:     s.ModelConfig,
		Depth:           s.Depth,
		StartedAt:       s.StartedAt,
		SystemPrompt:    s.SystemPrompt,
	}
}

func normalizeReadPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(dir, filepath.Base(abs))
	}
	return abs
}

type fileStamp struct {
	modTime time.Time
	size    int64
}

func stampOf(path string) (fileStamp, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}, false
	}
	return fileStamp{modTime: info.ModTime(), size: info.Size()}, true
}

func (s *Session) MarkRead(path string) {
	key := normalizeReadPath(path)
	stamp, _ := stampOf(path)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readFiles[key] = stamp
}

func (s *Session) HasRead(path string) bool {
	key := normalizeReadPath(path)
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.readFiles[key]
	return ok
}

func (s *Session) ChangedSinceRead(path string) bool {
	key := normalizeReadPath(path)
	s.mu.RLock()
	was, ok := s.readFiles[key]
	s.mu.RUnlock()
	if !ok {
		return false
	}
	now, ok := stampOf(path)
	return ok && (!now.modTime.Equal(was.modTime) || now.size != was.size)
}

func (s *Session) NextSubagentID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subagents++
	return fmt.Sprintf("%s-sub-%d", s.ID, s.subagents)
}

func (s *Session) NoteSubagentID(id string) {
	rest, ok := strings.CutPrefix(id, s.ID+"-sub-")
	if !ok {
		return
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > s.subagents {
		s.subagents = n
	}
}

func (s *Session) CWD() string {
	return s.cwd
}

func (s *Session) Dir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.dir == "" {
		return s.cwd
	}
	return s.dir
}

func (s *Session) SetDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
}

func (s *Session) ImageDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.imageDir
}

func (s *Session) SetImageDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.imageDir = dir
}
