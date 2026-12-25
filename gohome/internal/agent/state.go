package agent

import (
	"fmt"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

type SessionState struct {
	// Lock order: swapMu, then mu. No file I/O while mu is held (ADR-024).
	swapMu     sync.Mutex
	mu         sync.Mutex
	sess       *session.Session
	writer     *session.Writer
	lock       *session.Lock
	client     common.Client
	busy       bool
	pending    *SwapTarget
	pendingTag string
	model      ModelSettings
	imagesOff  bool
}

func NewSessionState(sess *session.Session, writer *session.Writer, client common.Client) *SessionState {
	s := &SessionState{sess: sess, writer: writer, client: client}
	if sess != nil {
		s.model = ModelSettings{Name: sess.Model, ConfigName: sess.ModelConfig}
	}
	return s
}

func (s *SessionState) Session() *session.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sess
}

func (s *SessionState) Writer() *session.Writer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writer
}

func (s *SessionState) SessionLock() *session.Lock {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lock
}

func (s *SessionState) SetSessionLock(l *session.Lock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lock = l
}

func (s *SessionState) MarkBusy() {
	s.swapMu.Lock()
	defer s.swapMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = true
}

func (s *SessionState) MarkIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
}

type SwapTarget struct {
	Session *session.Session
	Path    string
	New     bool
	Lock    *session.Lock
}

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
	return s.applySwapLocked(t)
}

func (s *SessionState) applySwapLocked(t SwapTarget) error {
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
	s.syncSessionModelLocked()
	s.mu.Unlock()

	if old != nil {
		old.Emit(session.SessionEnd{Reason: "switch"})
		_ = old.Close()
	}
	// Last: the old file must not be written without its lock (ADR-031).
	oldLock.ReleaseOrLog()
	return nil
}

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
	return tag, s.applySwapLocked(*t)
}

type ModelSettings struct {
	Name            string
	ConfigName      string
	MaxTokens       int
	Thinking        common.ThinkingMode
	ThinkingBudget  int
	ReasoningEffort string
	ContextWindow   int
}

func (ms ModelSettings) requestMaxTokens() int {
	if ms.MaxTokens > 0 {
		return ms.MaxTokens
	}
	return 4096
}

func (s *SessionState) ModelSettings() ModelSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.model
}

func (s *SessionState) SetModelSettings(ms ModelSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sameModel(s.model, ms) {
		s.imagesOff = false
	}
	s.model = ms
	s.syncSessionModelLocked()
}

func (s *SessionState) syncSessionModelLocked() {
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

func (s *SessionState) cutFile(w *session.Writer, n int64, modelThen ModelSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Truncate(n)
	if !sameModel(s.model, modelThen) {
		w.Emit(session.ModelChange{Model: s.model.Name, ModelConfig: s.model.ConfigName})
	}
}

func (s *SessionState) ClientAndModel() (common.Client, ModelSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.client, s.model
}

func (s *SessionState) SetClientAndModel(c common.Client, ms ModelSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.client = c
	s.model = ms
	s.imagesOff = false
	s.syncSessionModelLocked()
}

func sameModel(a, b ModelSettings) bool {
	return a.Name == b.Name && a.ConfigName == b.ConfigName
}

func (s *SessionState) ImagesOff() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.imagesOff
}

func (s *SessionState) TurnImagesOff(ms ModelSettings) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.imagesOff || !sameModel(s.model, ms) {
		return false
	}
	s.imagesOff = true
	return true
}
