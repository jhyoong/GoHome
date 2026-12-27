package headless

import (
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type SudoPassword struct {
	mu       sync.Mutex
	password string
	usedBy   string
}

func NewSudoPassword(password string) *SudoPassword {
	return &SudoPassword{password: password}
}

func (s *SudoPassword) For(req guard.ApprovalRequest) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.password != "" && req.NeedsSudoPassword {
		s.usedBy = req.ToolUseID
	}
	return s.password
}

func (s *SudoPassword) DropRejected(ev agent.Event) {
	if ev.Kind != agent.EventToolResult || ev.Result == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usedBy != "" && s.usedBy == ev.Result.ToolUseID && tools.SudoRejected(ev.Result.Content) {
		s.password = ""
	}
}
