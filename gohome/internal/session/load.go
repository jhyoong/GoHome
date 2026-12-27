package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func Load(path string) (*Session, error) { return load(path, false) }

func load(path string, live bool) (*Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("session: load %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	lastCompaction, err := lastCompactionLine(f)
	if err != nil {
		return nil, fmt.Errorf("session: scan %s: %w", path, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("session: scan %s: %w", path, err)
	}

	l := loader{path: path, live: live, logger: slog.Default(), lastCompaction: lastCompaction, line: -1, mayHaveRun: make(map[string]bool)}
	if live {
		l.logger = slog.New(slog.DiscardHandler)
	}
	err = forEachLine(f, func(raw []byte) bool {
		l.event(raw)
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("session: scan %s: %w", path, err)
	}
	return l.finish()
}

type loader struct {
	path           string
	live           bool
	logger         *slog.Logger
	lastCompaction int

	line    int
	damaged bool

	sess       *Session
	history    []common.Message
	subagents  int
	shellDir   string
	parked     *Parked
	ended      bool
	mayHaveRun map[string]bool
}

func (l *loader) event(raw []byte) {
	l.line++
	if l.damaged {
		l.clearPark()
		l.damaged = false
	}
	l.ended = false

	var envelope struct {
		Type string `json:"type"`
		TS   string `json:"ts"`
	}
	if !l.decode(raw, &envelope) {
		return
	}
	switch envelope.Type {
	case eventSessionStart:
		l.sessionStart(raw)
	case eventModelChange:
		l.modelChange(raw)
	case eventParked:
		l.park(raw)
	case eventApproval:
		// ADR-031: an allowed call may have run before a crash, so it is never
		// offered again.
		l.clearPark()
		l.wentOn()
	case eventUserMessage:
		l.userMessage(raw)
	case eventAssistantMessage:
		l.assistantMessage(raw)
	case eventToolResult:
		l.toolResult(raw)
	case eventSessionEnd:
		l.sessionEnd(raw, envelope.TS)
	case eventSubagentResumed:
		l.subagentResumed(raw)
	case eventSubagentSpawn:
		l.subagentSpawn(raw)
	case eventCompaction:
		l.compaction(raw)
	}
}

func (l *loader) decode(raw []byte, v any) bool {
	err := json.Unmarshal(raw, v)
	if err != nil {
		l.logger.Warn("session: skipping a line that does not decode", "path", l.path, "line", l.line+1, "err", err)
		l.damaged = true
	}
	return err == nil
}

func (l *loader) replaced() bool { return l.line < l.lastCompaction }

func (l *loader) wentOn() {
	l.parked = nil
	if l.sess != nil {
		l.sess.EndReason, l.sess.EndedAt = "", time.Time{}
	}
}

func (l *loader) clearPark() {
	if l.parked != nil {
		l.mayHaveRun[l.parked.ToolUseID] = true
		l.wentOn()
	}
}

func (l *loader) sessionStart(raw []byte) {
	var ev SessionStart
	if !l.decode(raw, &ev) {
		return
	}
	sess := NewSession(ev.ID, ev.CWD, ev.Model, ev.ModelConfig)
	sess.ParentID = ev.ParentID
	sess.ParentToolUseID = ev.ParentToolUseID
	sess.SystemPrompt = ev.SystemPrompt
	if ev.ParentToolUseID != "" {
		sess.ParentToolUseIDs = append(sess.ParentToolUseIDs, ev.ParentToolUseID)
	}
	sess.Depth = ev.Depth
	sess.StartedAt = ev.StartedAt
	l.sess = sess
}

func (l *loader) modelChange(raw []byte) {
	var ev ModelChange
	if !l.decode(raw, &ev) || l.sess == nil {
		return
	}
	l.sess.Model = ev.Model
	l.sess.ModelConfig = ev.ModelConfig
}

func (l *loader) park(raw []byte) {
	var ev Parked
	if !l.decode(raw, &ev) {
		return
	}
	l.parked = &ev
	delete(l.mayHaveRun, ev.ToolUseID)
}

func (l *loader) userMessage(raw []byte) {
	l.wentOn()
	if l.replaced() {
		return
	}
	var ev UserMessage
	if !l.decode(raw, &ev) {
		return
	}
	l.history = append(l.history, common.Message{Role: common.RoleUser, Content: ev.Content})
}

func (l *loader) assistantMessage(raw []byte) {
	l.wentOn()
	if l.replaced() {
		var ev struct {
			Usage *common.Usage `json:"usage"`
		}
		if l.decode(raw, &ev) {
			l.lastUsage(ev.Usage)
		}
		return
	}
	var ev AssistantMessage
	if !l.decode(raw, &ev) {
		return
	}
	l.lastUsage(ev.Usage)
	l.history = append(l.history, common.Message{
		Role:       common.RoleAssistant,
		Content:    ev.Content,
		StopReason: ev.StopReason,
	})
}

func (l *loader) lastUsage(u *common.Usage) {
	if u != nil && l.sess != nil {
		l.sess.LastUsage = *u
	}
}

func (l *loader) toolResult(raw []byte) {
	l.wentOn()
	if l.replaced() {
		var ev struct {
			Dir string `json:"dir"`
		}
		if l.decode(raw, &ev) {
			l.shellDir = ev.Dir
		}
		return
	}
	var ev ToolResult
	if !l.decode(raw, &ev) {
		return
	}
	l.shellDir = ev.Dir
	delete(l.mayHaveRun, ev.ToolUseID)
	blk := common.Block{
		Kind:       common.BlockToolResult,
		ToolUseID:  ev.ToolUseID,
		ResultText: ev.Content,
		IsError:    ev.IsError,
		Images:     ev.Images,
		Skip:       ev.Skip,
	}
	if n := len(l.history); n > 0 && l.history[n-1].Role == common.RoleTool {
		l.history[n-1].Content = append(l.history[n-1].Content, blk)
		return
	}
	l.history = append(l.history, common.Message{Role: common.RoleTool, Content: []common.Block{blk}})
}

func (l *loader) sessionEnd(raw []byte, ts string) {
	l.ended = true
	var ev SessionEnd
	if !l.decode(raw, &ev) || l.sess == nil {
		return
	}
	l.sess.EndReason = ev.Reason
	if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
		l.sess.EndedAt = t
	}
}

func (l *loader) subagentResumed(raw []byte) {
	var ev SubagentResumed
	if !l.decode(raw, &ev) || l.sess == nil {
		return
	}
	l.sess.ParentToolUseIDs = append(l.sess.ParentToolUseIDs, ev.ParentToolUseID)
}

func (l *loader) subagentSpawn(raw []byte) {
	var ev SubagentSpawn
	if l.decode(raw, &ev) && ev.Resumed {
		return
	}
	l.subagents++
}

func (l *loader) compaction(raw []byte) {
	l.parked = nil
	var ev Compaction
	if !l.decode(raw, &ev) {
		return
	}
	l.history = ev.History
	if len(ev.History) == 0 {
		l.history = []common.Message{{
			Role:    common.RoleUser,
			Content: []common.Block{{Kind: common.BlockText, Text: CompactSummaryPrefix + ev.Summary}},
		}}
	}
}

func (l *loader) finish() (*Session, error) {
	if l.damaged && !l.live {
		l.clearPark()
	}
	sess := l.sess
	if sess == nil {
		return nil, fmt.Errorf("session: no session_start found in %s", l.path)
	}
	if sess.StartedAt.IsZero() {
		return nil, fmt.Errorf("session: %s is from an older gohome version (session_start has no startedAt) and cannot be loaded", l.path)
	}

	if l.parked != nil && lastCall(l.history, l.parked.ToolUseID) != nil {
		sess.Parked = l.parked
	}
	sess.mayHaveRun = l.mayHaveRun
	sess.Ended = l.ended
	sess.History = l.history
	if l.live {
		n := openTurn(l.history)
		sess.History = l.history[:n]
		sess.repair(l.logger)
		sess.History = append(sess.History, l.history[n:]...)
	} else {
		sess.repair(l.logger)
		validateHistory(l.logger, sess.ID, sess.History)
	}
	sess.SetImageDir(ImageDirFor(l.path))
	sess.subagents = l.subagents
	if l.shellDir != "" {
		sess.SetDir(l.shellDir)
	}
	return sess, nil
}

var compactionPrefix = []byte(`{"type":"` + eventCompaction + `"`)

func lastCompactionLine(r io.Reader) (int, error) {
	last, line := -1, -1
	err := forEachLine(r, func(raw []byte) bool {
		line++
		if bytes.HasPrefix(raw, compactionPrefix) && json.Unmarshal(raw, new(Compaction)) == nil {
			last = line
		}
		return true
	})
	return last, err
}

func forEachLine(r io.Reader, fn func(line []byte) bool) error {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if trimmed := bytes.TrimRight(line, "\r\n"); len(trimmed) > 0 {
			if !fn(trimmed) {
				return nil
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
