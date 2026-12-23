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

// NewID returns a random 8-character lowercase base32 session identifier.
func NewID() string {
	buf := make([]byte, 5)
	_, _ = rand.Read(buf) // cannot fail since Go 1.24
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	return strings.ToLower(enc.EncodeToString(buf))
}

// Session holds all state for one agent session.
type Session struct {
	ID          string
	Depth       int
	ParentID    string
	Model       string
	ModelConfig string
	History     []common.Message
	StartedAt   time.Time

	// LastUsage is the usage of the last assistant message and EndReason
	// the reason of the last session_end. EndedAt is the time of the last
	// session_end. Both are empty when there is none or when the session went
	// on after it. Ended is true when session_end is the last line of the
	// file. Set by Load.
	LastUsage common.Usage
	EndReason string
	EndedAt   time.Time
	Ended     bool

	// ParentToolUseID is the ID of the parent's subagent tool_use block that
	// spawned this session. Empty for top-level sessions.
	ParentToolUseID string

	// ParentToolUseIDs lists the spawning tool_use ID first, then one per
	// resume, in file order. Set by Load.
	ParentToolUseIDs []string

	// Parked is the pending park: the run stopped at this call to wait for
	// the user's approval. Nil when none. Set by Load.
	Parked *Parked

	// SystemPrompt is the identity override recorded for a child session.
	// It replaces only the identity section of the system prompt. Empty when
	// the parent identity is used. Set by Load.
	SystemPrompt string

	cwd       string
	dir       string // shell folder; empty means cwd
	imageDir  string // folder for image copies
	mu        sync.RWMutex
	readFiles map[string]fileStamp

	// subagents counts subagents spawned by this session, including those
	// recorded in its file before a resume, so child IDs never repeat.
	subagents int
}

// NewSession creates a new Session with the given parameters.
// StartedAt is set to time.Now().UTC().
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

// Create makes a new session for a file under home and returns it with the
// file's path. The session's image folder is set next to that file.
func Create(home, id, cwd, model, modelConfig string) (*Session, string) {
	s := NewSession(id, cwd, model, modelConfig)
	path := SessionPath(home, cwd, id, s.StartedAt)
	s.SetImageDir(ImageDirFor(path))
	return s, path
}

// StartEvent returns the session_start event that records s at the top of its
// file.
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

// normalizeReadPath returns a clean absolute form of path so that
// "foo.go", "./foo.go" and an absolute path to the same file match.
// Relative paths resolve against the process working directory.
// Symlinks are resolved so a link and its target match. If the file does
// not exist, the parent folder is resolved and the base name joined back.
// If that also fails, the clean absolute path is used.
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

// fileStamp is the modification time and size a file had when it was read.
// A file that could not be inspected gets the zero value.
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

// MarkRead records that path has been read in this session, with the
// file's modification time and size as they are now.
// Safe for concurrent use.
func (s *Session) MarkRead(path string) {
	key := normalizeReadPath(path)
	stamp, _ := stampOf(path)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readFiles[key] = stamp
}

// HasRead reports whether path was previously marked as read.
// Safe for concurrent use.
func (s *Session) HasRead(path string) bool {
	key := normalizeReadPath(path)
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.readFiles[key]
	return ok
}

// ChangedSinceRead reports whether the file at path has a different
// modification time or size than when it was last marked as read. It is
// false for a path that was never marked or that cannot be inspected now.
// Safe for concurrent use.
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

// NextSubagentID returns a new child session ID of the form
// "<ID>-sub-N". Safe for concurrent use.
func (s *Session) NextSubagentID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subagents++
	return fmt.Sprintf("%s-sub-%d", s.ID, s.subagents)
}

// NoteSubagentID raises the subagent count to N when id is "<ID>-sub-N", so
// NextSubagentID never returns an ID already used on disk. Other IDs are
// ignored. Safe for concurrent use.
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

// CWD returns the folder gohome was launched in (the project folder).
func (s *Session) CWD() string {
	return s.cwd
}

// Dir returns the current shell folder. It starts at CWD and changes when a
// shell call ends in another folder. Safe for concurrent use.
func (s *Session) Dir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.dir == "" {
		return s.cwd
	}
	return s.dir
}

// SetDir sets the current shell folder. Safe for concurrent use.
func (s *Session) SetDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
}

// ImageDir returns the folder that holds this session's image copies. Safe
// for concurrent use.
func (s *Session) ImageDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.imageDir
}

// SetImageDir sets the folder for this session's image copies. Safe for
// concurrent use.
func (s *Session) SetImageDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.imageDir = dir
}
