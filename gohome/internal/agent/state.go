package agent

import (
	"fmt"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// SessionState guards the current session and writer behind a mutex,
// allowing safe swaps (e.g. /resume, /new) even while the agent loop
// is running. When the agent is busy, a swap is queued as "pending"
// and applied later via DrainPending.
type SessionState struct {
	// swapMu is held for a whole swap, including opening the new session
	// file and closing the old one, and by MarkBusy, so a run never starts
	// in the middle of a swap. mu is held only to read or replace values,
	// so readers such as Turn never wait for a swap's file I/O. Lock order:
	// swapMu, then mu.
	swapMu     sync.Mutex
	mu         sync.Mutex
	sess       *session.Session
	writer     *session.Writer
	lock       *session.Lock // lock of the file writer appends to; nil for a subagent
	client     common.Client
	busy       bool
	pending    *SwapTarget
	pendingTag string
	model      ModelSettings
	// imagesOff is set after the server rejected a request with images.
	// Requests then send text placeholders instead of images. It is reset
	// when the model or the session changes, and never saved.
	imagesOff bool
}

// NewSessionState creates a SessionState with an initial session, writer, and
// LLM client. The model settings start with the session's model and config
// name and no limits; use SetModelSettings to set them.
func NewSessionState(sess *session.Session, writer *session.Writer, client common.Client) *SessionState {
	s := &SessionState{sess: sess, writer: writer, client: client}
	if sess != nil {
		s.model = ModelSettings{Name: sess.Model, ConfigName: sess.ModelConfig}
	}
	return s
}

// Session returns the current session.
func (s *SessionState) Session() *session.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sess
}

// Writer returns the current writer.
func (s *SessionState) Writer() *session.Writer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writer
}

// SessionLock returns the lock of the current session file. It is nil when
// none was set, as for a subagent, whose parent's lock covers its file.
func (s *SessionState) SessionLock() *session.Lock {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lock
}

// SetSessionLock hands over the lock of the session the state was made with.
// Later swaps replace it.
func (s *SessionState) SetSessionLock(l *session.Lock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lock = l
}

// MarkBusy marks the agent as busy (inside Run). While busy, Swap
// calls queue the swap instead of executing it immediately. A swap that
// is being applied finishes first.
func (s *SessionState) MarkBusy() {
	s.swapMu.Lock()
	defer s.swapMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = true
}

// MarkIdle marks the agent as idle (between runs).
func (s *SessionState) MarkIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
}

// SwapTarget is the session a swap makes active, and its session file.
type SwapTarget struct {
	Session *session.Session
	Path    string // the session file; the new writer appends to it
	New     bool   // a new session: write its session_start line first
	// Lock is the held lock of Path. Swap takes it over in every case: it is
	// released when the swap fails or a newer swap replaces it.
	Lock *session.Lock
}

// Swap makes t the active session. If the agent is busy, t is stored as
// pending (replacing any earlier one) and Swap returns nil; DrainPending
// applies it later. Otherwise it is applied now, and an earlier pending swap
// is dropped, so it cannot be applied on top of this newer one (follow-up
// 71). The new session takes the active model settings, so a resumed session
// uses the current model.
//
// Swap takes values, not a function, so nothing runs under the lock that
// could call back into the state (ADR-024).
func (s *SessionState) Swap(tag string, t SwapTarget) error {
	s.swapMu.Lock()
	defer s.swapMu.Unlock()
	s.mu.Lock()
	busy, dropped := s.busy, s.pending
	if busy {
		s.pending = &t
		s.pendingTag = tag
	} else {
		s.pending = nil
		s.pendingTag = ""
	}
	s.mu.Unlock()
	if dropped != nil {
		dropped.Lock.ReleaseOrLog()
	}
	if busy {
		return nil
	}
	return s.applySwap(t)
}

// applySwap opens the writer for t, replaces the session and writer, then
// ends and closes the old writer. The old lock is released last, so the old
// file is never written without it. Only the replace holds s.mu, not the file
// I/O. If the open fails, the old writer and lock stay in use and t.Lock is
// released. Callers must hold s.swapMu.
func (s *SessionState) applySwap(t SwapTarget) error {
	w, err := session.OpenWriter(t.Path)
	if err != nil {
		t.Lock.ReleaseOrLog()
		return fmt.Errorf("open writer: %w", err)
	}
	if t.New {
		w.Emit(t.Session.StartEvent())
	}

	s.mu.Lock()
	old, oldLock := s.writer, s.lock
	s.sess = t.Session
	s.writer = w
	s.lock = t.Lock
	s.imagesOff = false
	s.syncSessionModel()
	s.mu.Unlock()

	if old != nil {
		old.Emit(session.SessionEnd{Reason: "switch"})
		_ = old.Close()
	}
	oldLock.ReleaseOrLog()
	return nil
}

// DrainPending applies and clears any pending swap. Returns the tag
// of the pending swap, or "" if there was nothing pending.
func (s *SessionState) DrainPending() (tag string, err error) {
	s.swapMu.Lock()
	defer s.swapMu.Unlock()
	s.mu.Lock()
	t, tag := s.pending, s.pendingTag
	s.pending = nil
	s.pendingTag = ""
	s.mu.Unlock()
	if t == nil {
		return "", nil
	}
	return tag, s.applySwap(*t)
}

// ModelSettings is the active model and its per-request limits.
type ModelSettings struct {
	Name            string // model name sent to the LLM
	ConfigName      string // key of the model config in settings
	MaxTokens       int    // if > 0, overrides the default 4096 per-turn token limit
	Thinking        common.ThinkingMode
	ThinkingBudget  int // token budget, used only in budget mode
	ReasoningEffort string
	ContextWindow   int // context window of the model in tokens; used for compaction
}

// requestMaxTokens is the per-turn output token limit: MaxTokens, or 4096
// when it is not set.
func (ms ModelSettings) requestMaxTokens() int {
	if ms.MaxTokens > 0 {
		return ms.MaxTokens
	}
	return 4096
}

// ModelSettings returns the active model settings.
func (s *SessionState) ModelSettings() ModelSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.model
}

// SetModelSettings replaces the active model settings and updates the
// current session's model and config name to match.
func (s *SessionState) SetModelSettings(ms ModelSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sameModel(s.model, ms) {
		s.imagesOff = false
	}
	s.model = ms
	s.syncSessionModel()
}

// syncSessionModel copies the active model name and config name onto the
// current session. A change is written to the session file, so a resumed
// session records the model it now uses. Callers must hold s.mu.
func (s *SessionState) syncSessionModel() {
	if s.sess == nil {
		return
	}
	changed := s.sess.Model != s.model.Name || s.sess.ModelConfig != s.model.ConfigName
	if changed && s.writer != nil {
		s.writer.Emit(session.ModelChange{Model: s.model.Name, ModelConfig: s.model.ConfigName})
	}
	s.sess.Model = s.model.Name
	s.sess.ModelConfig = s.model.ConfigName
}

// ClientAndModel returns the current LLM client and the active model
// settings under one lock, so the pair always belongs to the same model.
func (s *SessionState) ClientAndModel() (common.Client, ModelSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.client, s.model
}

// SetClientAndModel replaces the LLM client and the active model settings
// under one lock, so ClientAndModel never sees one without the other. It
// updates the current session's model and config name like SetModelSettings.
func (s *SessionState) SetClientAndModel(c common.Client, ms ModelSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.client = c
	s.model = ms
	s.imagesOff = false
	s.syncSessionModel()
}

// sameModel reports whether a and b name the same model config and model.
func sameModel(a, b ModelSettings) bool {
	return a.Name == b.Name && a.ConfigName == b.ConfigName
}

// ImagesOff reports whether requests send text placeholders instead of
// images, because the server rejected a request with images.
func (s *SessionState) ImagesOff() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.imagesOff
}

// TurnImagesOff makes requests send text placeholders instead of images, when
// ms is still the active model. It reports whether this changed anything.
func (s *SessionState) TurnImagesOff(ms ModelSettings) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.imagesOff || !sameModel(s.model, ms) {
		return false
	}
	s.imagesOff = true
	return true
}
