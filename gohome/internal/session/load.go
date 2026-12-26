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

	logger := slog.Default()
	if live {
		logger = slog.New(slog.DiscardHandler)
	}

	lastCompaction, err := lastCompactionLine(f)
	if err != nil {
		return nil, fmt.Errorf("session: scan %s: %w", path, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("session: scan %s: %w", path, err)
	}

	var sess *Session
	var history []common.Message
	spawned := 0
	shellDir := ""
	var parked *Parked
	ended := false
	wentOn := func() {
		parked = nil
		if sess != nil {
			sess.EndReason, sess.EndedAt = "", time.Time{}
		}
	}

	mayHaveRun := make(map[string]bool)
	clearPark := func() {
		if parked != nil {
			mayHaveRun[parked.ToolUseID] = true
			wentOn()
		}
	}

	line := -1
	damaged := false
	decode := func(raw []byte, v any) bool {
		err := json.Unmarshal(raw, v)
		if err != nil {
			logger.Warn("session: skipping a line that does not decode", "path", path, "line", line+1, "err", err)
			damaged = true
		}
		return err == nil
	}
	err = forEachLine(f, func(raw []byte) bool {
		line++
		if damaged {
			clearPark()
			damaged = false
		}
		ended = false
		replaced := line < lastCompaction

		var envelope struct {
			Type string `json:"type"`
			TS   string `json:"ts"`
		}
		if !decode(raw, &envelope) {
			return true
		}

		switch envelope.Type {
		case "session_start":
			var ev SessionStart
			if !decode(raw, &ev) {
				return true
			}
			sess = NewSession(ev.ID, ev.CWD, ev.Model, ev.ModelConfig)
			sess.ParentID = ev.ParentID
			sess.ParentToolUseID = ev.ParentToolUseID
			sess.SystemPrompt = ev.SystemPrompt
			if ev.ParentToolUseID != "" {
				sess.ParentToolUseIDs = append(sess.ParentToolUseIDs, ev.ParentToolUseID)
			}
			sess.Depth = ev.Depth
			sess.StartedAt = ev.StartedAt

		case "model_change":
			var ev ModelChange
			if !decode(raw, &ev) || sess == nil {
				return true
			}
			sess.Model = ev.Model
			sess.ModelConfig = ev.ModelConfig

		case "parked":
			var ev Parked
			if !decode(raw, &ev) {
				return true
			}
			parked = &ev
			delete(mayHaveRun, ev.ToolUseID)

		case "approval":
			// ADR-031: an allowed call may have run before a crash, so it is never
			// offered again.
			clearPark()
			wentOn()

		case "user_message":
			wentOn()
			if replaced {
				return true
			}
			var ev UserMessage
			if !decode(raw, &ev) {
				return true
			}
			history = append(history, common.Message{
				Role:    common.RoleUser,
				Content: ev.Content,
			})

		case "assistant_message":
			wentOn()
			if replaced {
				var ev struct {
					Usage *common.Usage `json:"usage"`
				}
				if decode(raw, &ev) && ev.Usage != nil && sess != nil {
					sess.LastUsage = *ev.Usage
				}
				return true
			}
			var ev AssistantMessage
			if !decode(raw, &ev) {
				return true
			}
			if ev.Usage != nil && sess != nil {
				sess.LastUsage = *ev.Usage
			}
			history = append(history, common.Message{
				Role:       common.RoleAssistant,
				Content:    ev.Content,
				StopReason: ev.StopReason,
			})

		case "tool_result":
			wentOn()
			if replaced {
				var ev struct {
					Dir string `json:"dir"`
				}
				if decode(raw, &ev) {
					shellDir = ev.Dir
				}
				return true
			}
			var ev ToolResult
			if !decode(raw, &ev) {
				return true
			}
			shellDir = ev.Dir
			delete(mayHaveRun, ev.ToolUseID)
			blk := common.Block{
				Kind:       common.BlockToolResult,
				ToolUseID:  ev.ToolUseID,
				ResultText: ev.Content,
				IsError:    ev.IsError,
				Images:     ev.Images,
				Skip:       ev.Skip,
			}
			if n := len(history); n > 0 && history[n-1].Role == common.RoleTool {
				history[n-1].Content = append(history[n-1].Content, blk)
			} else {
				history = append(history, common.Message{
					Role:    common.RoleTool,
					Content: []common.Block{blk},
				})
			}

		case "session_end":
			ended = true
			var ev SessionEnd
			if !decode(raw, &ev) || sess == nil {
				return true
			}
			sess.EndReason = ev.Reason
			if t, err := time.Parse(time.RFC3339Nano, envelope.TS); err == nil {
				sess.EndedAt = t
			}

		case "subagent_resumed":
			var ev SubagentResumed
			if !decode(raw, &ev) || sess == nil {
				return true
			}
			sess.ParentToolUseIDs = append(sess.ParentToolUseIDs, ev.ParentToolUseID)

		case "subagent_spawn":
			var ev SubagentSpawn
			if decode(raw, &ev) && ev.Resumed {
				return true
			}
			spawned++

		case "compaction":
			parked = nil
			var ev Compaction
			if !decode(raw, &ev) {
				return true
			}
			if len(ev.History) > 0 {
				history = ev.History
			} else {
				history = []common.Message{
					{
						Role: common.RoleUser,
						Content: []common.Block{
							{Kind: common.BlockText, Text: CompactSummaryPrefix + ev.Summary},
						},
					},
				}
			}
		}
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("session: scan %s: %w", path, err)
	}
	if damaged && !live {
		clearPark()
	}
	if sess == nil {
		return nil, fmt.Errorf("session: no session_start found in %s", path)
	}
	if sess.StartedAt.IsZero() {
		return nil, fmt.Errorf("session: %s is from an older gohome version (session_start has no startedAt) and cannot be loaded", path)
	}

	if parked != nil && lastCall(history, parked.ToolUseID) != nil {
		sess.Parked = parked
	}
	sess.mayHaveRun = mayHaveRun
	sess.Ended = ended
	sess.History = history
	if live {
		n := openTurn(history)
		sess.History = history[:n]
		sess.repair(logger)
		sess.History = append(sess.History, history[n:]...)
	} else {
		sess.repair(logger)
		validateHistory(logger, sess.ID, sess.History)
	}
	sess.SetImageDir(ImageDirFor(path))
	sess.subagents = spawned
	if shellDir != "" {
		sess.SetDir(shellDir)
	}
	return sess, nil
}

var compactionPrefix = []byte(`{"type":"compaction"`)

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
