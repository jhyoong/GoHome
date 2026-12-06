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

// Load reads a JSONL session file and reconstructs the Session metadata and
// conversation history.
//
// Event types handled:
//   - session_start  -> Session metadata (id, cwd, model, modelConfig, depth, parentId, startedAt)
//   - session_start also records the child's systemPrompt and parentToolUseId
//   - subagent_resumed -> appends its parentToolUseId to Session.ParentToolUseIDs
//   - model_change   -> replaces the session's model and modelConfig
//   - user_message   -> common.Message{Role: RoleUser}
//   - assistant_message -> common.Message{Role: RoleAssistant}
//   - tool_result    -> BlockToolResult; consecutive results are merged into
//     one common.Message{Role: RoleTool}, matching the live agent loop;
//     its dir field restores the shell folder (the last one wins)
//   - compaction     -> replaces the history so far
//   - session_end    -> sets EndReason and EndedAt (from the envelope ts);
//     the last one wins
//
// The usage of each assistant_message sets LastUsage and adds to TotalTokens.
//
// Events approval, subagent_spawn, subagent_done are ignored for
// history reconstruction. subagent_spawn events are counted (except resumed ones) so
// new child IDs continue the numbering. After replay, any tool_use without a recorded
// result gets a synthetic error result so the history is valid to resend.
//
// A compaction replaces all history before it, so messages before the last
// compaction are not decoded in full: only their usage and shell folder are
// read.
func Load(path string) (*Session, []common.Message, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("session: load %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	lastCompaction, err := lastCompactionLine(f)
	if err != nil {
		return nil, nil, fmt.Errorf("session: scan %s: %w", path, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, fmt.Errorf("session: scan %s: %w", path, err)
	}

	var sess *Session
	var history []common.Message
	spawned := 0
	// shellDir is the shell folder from the last tool result ("" is the
	// project folder).
	shellDir := ""

	line := -1
	err = forEachLine(f, func(raw []byte) {
		line++
		// replaced is true for lines whose messages a later compaction drops.
		replaced := line < lastCompaction

		var envelope struct {
			Type string `json:"type"`
			TS   string `json:"ts"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return
		}

		switch envelope.Type {
		case "session_start":
			var ev struct {
				ID          string    `json:"id"`
				ParentID    string    `json:"parentId"`
				CWD         string    `json:"cwd"`
				Model       string    `json:"model"`
				ModelConfig string    `json:"modelConfig"`
				Depth       int       `json:"depth"`
				StartedAt   time.Time `json:"startedAt"`
				TS          string    `json:"ts"`

				ParentToolUseID string `json:"parentToolUseId"`
				SystemPrompt    string `json:"systemPrompt"`
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				return
			}
			sess = NewSession(ev.ID, ev.CWD, ev.Model, ev.ModelConfig)
			sess.ParentID = ev.ParentID
			sess.ParentToolUseID = ev.ParentToolUseID
			sess.SystemPrompt = ev.SystemPrompt
			if ev.ParentToolUseID != "" {
				sess.ParentToolUseIDs = append(sess.ParentToolUseIDs, ev.ParentToolUseID)
			}
			sess.Depth = ev.Depth
			// Prefer explicit StartedAt field; fall back to envelope ts.
			if !ev.StartedAt.IsZero() {
				sess.StartedAt = ev.StartedAt
			} else if t, err := time.Parse(time.RFC3339, ev.TS); err == nil {
				sess.StartedAt = t
			}

		case "model_change":
			var ev ModelChange
			if sess == nil || json.Unmarshal(raw, &ev) != nil {
				return
			}
			sess.Model = ev.Model
			sess.ModelConfig = ev.ModelConfig

		case "user_message":
			if replaced {
				return
			}
			var ev struct {
				Content []common.Block `json:"content"`
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				return
			}
			history = append(history, common.Message{
				Role:    common.RoleUser,
				Content: ev.Content,
			})

		case "assistant_message":
			if replaced {
				var ev struct {
					Usage *common.Usage `json:"usage"`
				}
				if json.Unmarshal(raw, &ev) == nil && ev.Usage != nil && sess != nil {
					addUsage(sess, *ev.Usage)
				}
				return
			}
			var ev struct {
				Content    []common.Block `json:"content"`
				StopReason string         `json:"stopReason"`
				Usage      *common.Usage  `json:"usage"`
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				return
			}
			if ev.Usage != nil && sess != nil {
				addUsage(sess, *ev.Usage)
			}
			history = append(history, common.Message{
				Role:       common.RoleAssistant,
				Content:    ev.Content,
				StopReason: ev.StopReason,
			})

		case "tool_result":
			if replaced {
				var ev struct {
					Dir string `json:"dir"`
				}
				if json.Unmarshal(raw, &ev) == nil {
					shellDir = ev.Dir
				}
				return
			}
			var ev struct {
				ToolUseID string `json:"toolUseId"`
				Content   string `json:"content"`
				IsError   bool   `json:"isError"`
				Dir       string `json:"dir"`
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				return
			}
			shellDir = ev.Dir
			blk := common.Block{
				Kind:       common.BlockToolResult,
				ToolUseID:  ev.ToolUseID,
				ResultText: ev.Content,
				IsError:    ev.IsError,
			}
			// The live loop sends all results of one assistant turn as a
			// single RoleTool message, so merge consecutive results.
			if n := len(history); n > 0 && history[n-1].Role == common.RoleTool {
				history[n-1].Content = append(history[n-1].Content, blk)
			} else {
				history = append(history, common.Message{
					Role:    common.RoleTool,
					Content: []common.Block{blk},
				})
			}

		case "session_end":
			var ev SessionEnd
			if sess == nil || json.Unmarshal(raw, &ev) != nil {
				return
			}
			sess.EndReason = ev.Reason
			if t, err := time.Parse(time.RFC3339Nano, envelope.TS); err == nil {
				sess.EndedAt = t
			}

		case "subagent_resumed":
			var ev SubagentResumed
			if sess == nil || json.Unmarshal(raw, &ev) != nil {
				return
			}
			sess.ParentToolUseIDs = append(sess.ParentToolUseIDs, ev.ParentToolUseID)

		case "subagent_spawn":
			var ev SubagentSpawn
			if json.Unmarshal(raw, &ev) == nil && ev.Resumed {
				return
			}
			spawned++

		case "compaction":
			var ev struct {
				Summary string           `json:"summary"`
				History []common.Message `json:"history"`
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				return
			}
			if len(ev.History) > 0 {
				history = make([]common.Message, len(ev.History))
				copy(history, ev.History)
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
	})
	if err != nil {
		return nil, nil, fmt.Errorf("session: scan %s: %w", path, err)
	}
	if sess == nil {
		return nil, nil, fmt.Errorf("session: no session_start found in %s", path)
	}

	history = repairToolResults(slog.Default(), sess.ID, history)
	sess.History = history
	sess.subagents = spawned
	if shellDir != "" {
		sess.SetDir(shellDir)
	}
	validateHistory(slog.Default(), sess.ID, history)
	return sess, history, nil
}

// addUsage records the usage of one assistant message.
func addUsage(sess *Session, u common.Usage) {
	sess.LastUsage = u
	sess.TotalTokens += u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// compactionPrefix starts every compaction line: encode writes "type" first.
var compactionPrefix = []byte(`{"type":"compaction"`)

// lastCompactionLine returns the index of the last compaction line in r,
// counting lines the way forEachLine does, or -1 if there is none. It does
// not decode JSON.
func lastCompactionLine(r io.Reader) (int, error) {
	last, line := -1, -1
	err := forEachLine(r, func(raw []byte) {
		line++
		if bytes.HasPrefix(raw, compactionPrefix) {
			last = line
		}
	})
	return last, err
}

// forEachLine calls fn for every non-empty line in r. Unlike bufio.Scanner it
// has no line length limit, so large tool results and compaction events are
// read intact. The slice passed to fn is only valid during the call.
func forEachLine(r io.Reader, fn func(line []byte)) error {
	return forEachLineUntil(r, func(line []byte) bool {
		fn(line)
		return true
	})
}

// forEachLineUntil is forEachLine, but stops reading as soon as fn returns
// false.
func forEachLineUntil(r io.Reader, fn func(line []byte) bool) error {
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
