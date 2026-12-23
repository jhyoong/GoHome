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
// conversation history (Session.History).
//
// Rules that are not obvious:
//   - Consecutive tool_result events are merged into one RoleTool message,
//     as the live agent loop sends them. The last tool_result dir restores
//     the shell folder.
//   - A compaction replaces the history before it. Messages before the last
//     compaction are not decoded in full: only their usage and shell folder
//     are read.
//   - Usage of each assistant_message sets LastUsage.
//   - session_end sets EndReason and EndedAt (from the envelope ts); the
//     last one wins. A later user_message, assistant_message, tool_result or
//     approval clears both: the session went on. Ended is true only when
//     session_end is the last line. subagent_resumed adds to
//     ParentToolUseIDs.
//   - subagent_spawn events, except resumed ones, are counted so new child
//     IDs continue the numbering.
//   - After replay, a tool_use with no recorded result gets a synthetic
//     error result so the history is valid to resend.
//   - A file whose session_start has no startedAt is from an older gohome
//     version and returns an error.
//   - A parked event is pending until a later user_message,
//     assistant_message, tool_result, approval or compaction line. The
//     others (session_end, warning, model_change, subagent_*) do not clear
//     it. A pending park is set in Session.Parked, and the parked call and
//     the calls after it get no synthetic result. If the parked ID is not a
//     tool_use of the last assistant message, the session is not parked.
//   - Approval (except as above) and subagent_done events are ignored.
func Load(path string) (*Session, error) { return load(path, false) }

// load is Load, or LoadLive when live is set.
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

	var sess *Session
	var history []common.Message
	spawned := 0
	// shellDir is the shell folder from the last tool result ("" is the
	// project folder).
	shellDir := ""
	// parked is the pending park, nil when none.
	var parked *Parked
	ended := false // the last line is session_end
	// wentOn is for a line that shows the session went on after a park or an
	// end.
	wentOn := func() {
		parked = nil
		if sess != nil {
			sess.EndReason, sess.EndedAt = "", time.Time{}
		}
	}

	line := -1
	err = forEachLine(f, func(raw []byte) bool {
		line++
		ended = false
		// replaced is true for lines whose messages a later compaction drops.
		replaced := line < lastCompaction

		var envelope struct {
			Type string `json:"type"`
			TS   string `json:"ts"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return true
		}

		switch envelope.Type {
		case "session_start":
			var ev SessionStart
			if err := json.Unmarshal(raw, &ev); err != nil {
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
			// A zero StartedAt means a file from an older gohome version;
			// Load rejects it after the replay.
			sess.StartedAt = ev.StartedAt

		case "model_change":
			var ev ModelChange
			if sess == nil || json.Unmarshal(raw, &ev) != nil {
				return true
			}
			sess.Model = ev.Model
			sess.ModelConfig = ev.ModelConfig

		case "parked":
			var ev Parked
			if json.Unmarshal(raw, &ev) != nil {
				return true
			}
			parked = &ev

		case "approval":
			wentOn()

		case "user_message":
			wentOn()
			if replaced {
				return true
			}
			var ev UserMessage
			if err := json.Unmarshal(raw, &ev); err != nil {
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
				if json.Unmarshal(raw, &ev) == nil && ev.Usage != nil && sess != nil {
					sess.LastUsage = *ev.Usage
				}
				return true
			}
			var ev AssistantMessage
			if err := json.Unmarshal(raw, &ev); err != nil {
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
				if json.Unmarshal(raw, &ev) == nil {
					shellDir = ev.Dir
				}
				return true
			}
			var ev ToolResult
			if err := json.Unmarshal(raw, &ev); err != nil {
				return true
			}
			shellDir = ev.Dir
			blk := common.Block{
				Kind:       common.BlockToolResult,
				ToolUseID:  ev.ToolUseID,
				ResultText: ev.Content,
				IsError:    ev.IsError,
				Images:     ev.Images,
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
			ended = true
			var ev SessionEnd
			if sess == nil || json.Unmarshal(raw, &ev) != nil {
				return true
			}
			sess.EndReason = ev.Reason
			if t, err := time.Parse(time.RFC3339Nano, envelope.TS); err == nil {
				sess.EndedAt = t
			}

		case "subagent_resumed":
			var ev SubagentResumed
			if sess == nil || json.Unmarshal(raw, &ev) != nil {
				return true
			}
			sess.ParentToolUseIDs = append(sess.ParentToolUseIDs, ev.ParentToolUseID)

		case "subagent_spawn":
			var ev SubagentSpawn
			if json.Unmarshal(raw, &ev) == nil && ev.Resumed {
				return true
			}
			spawned++

		case "compaction":
			parked = nil
			var ev Compaction
			if err := json.Unmarshal(raw, &ev); err != nil {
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
	if sess == nil {
		return nil, fmt.Errorf("session: no session_start found in %s", path)
	}
	if sess.StartedAt.IsZero() {
		return nil, fmt.Errorf("session: %s is from an older gohome version (session_start has no startedAt) and cannot be loaded", path)
	}

	if parked != nil && parkedCallIsOpen(history, parked.ToolUseID) {
		sess.Parked = parked
	}
	sess.Ended = ended
	sess.History = history
	if live {
		n := openTurn(history)
		sess.History = history[:n]
		sess.repair(slog.New(slog.DiscardHandler))
		sess.History = append(sess.History, history[n:]...)
	} else {
		sess.repair(slog.Default())
		validateHistory(slog.Default(), sess.ID, sess.History)
	}
	sess.SetImageDir(ImageDirFor(path))
	sess.subagents = spawned
	if shellDir != "" {
		sess.SetDir(shellDir)
	}
	return sess, nil
}

// compactionPrefix starts every compaction line: EncodeEvent writes "type" first.
var compactionPrefix = []byte(`{"type":"compaction"`)

// lastCompactionLine returns the index of the last compaction line in r,
// counting lines the way forEachLine does, or -1 if there is none. Lines that
// start like a compaction but do not decode (for example, cut short by a full
// disk) are skipped.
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

// forEachLine calls fn for every non-empty line in r, and stops reading as
// soon as fn returns false. Unlike bufio.Scanner it has no line length limit,
// so large tool results and compaction events are read intact. The slice
// passed to fn is only valid during the call.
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
