package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// Run drives the full agentic loop: it repeatedly calls Turn and dispatches
// tool calls until the LLM stops requesting tools or the context is cancelled.
//
// Session context is injected into ctx so that tools can access session state.
func (a *Agent) Run(ctx context.Context, sess *session.Session) error {
	a.State.MarkBusy()
	defer a.State.MarkIdle()

	// Inject session into ctx so tools can call tools.SessionFrom(ctx).
	tctx := tools.WithSession(ctx, sess)

	defer func() {
		a.Frontend.Emit(sess.ID, Event{
			Kind:      EventRunDone,
			SessionID: sess.ID,
		})
	}()

	for {
		// Compact before the request if it would pass the threshold. This
		// also catches large tool results added since the last request.
		a.compactIfLarge(tctx, sess)
		if ctx.Err() != nil {
			return ctx.Err()
		}

		a.Frontend.Emit(sess.ID, Event{
			Kind:      EventSending,
			SessionID: sess.ID,
		})
		_, usage, err := a.Turn(tctx, sess)
		if err != nil {
			if ctx.Err() != nil {
				a.Frontend.Emit(sess.ID, Event{
					Kind:       EventTurnDone,
					SessionID:  sess.ID,
					StopReason: "cancelled",
				})
				return ctx.Err()
			}
			a.markRunFailed(sess, err)
			return err
		}

		if usage != nil {
			a.markSize(sess, *usage)
		}

		// Find the last assistant message.
		var toolUseBlocks []common.Block
		if len(sess.History) > 0 {
			last := sess.History[len(sess.History)-1]
			if last.Role == common.RoleAssistant {
				for _, b := range last.Content {
					if b.Kind == common.BlockToolUse {
						toolUseBlocks = append(toolUseBlocks, b)
					}
				}
			}
		}

		// No tool calls: check for a pending steer before exiting.
		if len(toolUseBlocks) == 0 {
			// A cancel during compaction must not start another turn.
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if steerText := a.drainSteer(); steerText != "" {
				a.deliverSteer(sess, steerText)
				continue
			}
			return nil
		}

		// Dispatch each tool call, checking for mid-turn steering between calls.
		// When a steer is detected, remaining tool calls get synthetic
		// "skipped" results so the RoleTool message has one result per
		// tool_use block (required by the API contract).
		var resultBlocks []common.Block
		var firstDenied *DeniedError
		var steerText string
		for i, block := range toolUseBlocks {
			// Check for steering before each tool call (except the first).
			if i > 0 && steerText == "" {
				steerText = a.drainSteer()
			}

			// Cancelled (during compaction or an earlier call): record a
			// skip result for each remaining call so history stays valid.
			if ctx.Err() != nil {
				resultBlocks = append(resultBlocks,
					a.recordToolResult(sess, block.ToolUseID, "skipped: cancelled", true, 0))
				continue
			}

			// If steered, synthesise a skip result instead of executing.
			if steerText != "" {
				resultBlocks = append(resultBlocks,
					a.recordToolResult(sess, block.ToolUseID, steerSkipMsg, true, 0))
				continue
			}

			// Invalid input JSON: do not send it through the guard or the tool.
			if block.InvalidInput {
				resultBlocks = append(resultBlocks,
					a.recordToolResult(sess, block.ToolUseID, invalidToolInputMsg, true, 0))
				continue
			}

			content, isError, elapsed, denied := a.dispatchTool(tctx, sess, block)

			if denied != nil && firstDenied == nil {
				firstDenied = denied
			}

			resultBlocks = append(resultBlocks,
				a.recordToolResult(sess, block.ToolUseID, content, isError, elapsed))
		}

		// Append collected results as a single RoleTool message.
		if len(resultBlocks) > 0 {
			sess.History = append(sess.History, common.Message{
				Role:    common.RoleTool,
				Content: resultBlocks,
			})
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Final steer check after all tool calls (catches messages that arrived
		// during the last tool execution).
		if steerText == "" {
			steerText = a.drainSteer()
		}
		if steerText != "" {
			a.deliverSteer(sess, steerText)
		}

		if firstDenied != nil {
			a.Frontend.Emit(sess.ID, Event{
				Kind:      EventToolDenied,
				SessionID: sess.ID,
			})
			return firstDenied
		}
	}
}

// markRunFailed appends and persists an assistant message saying the run
// failed, so the last message is not left unanswered: the user sees it on
// resume, the model sees it on the next turn, and roles still alternate.
// Turn only fails before it appends an assistant message, so the history
// ends with a user or tool message here.
func (a *Agent) markRunFailed(sess *session.Session, err error) {
	blocks := []common.Block{{Kind: common.BlockText, Text: runFailedPrefix + err.Error()}}
	sess.History = append(sess.History, common.Message{Role: common.RoleAssistant, Content: blocks})
	if w := a.State.Writer(); w != nil {
		w.Emit(session.AssistantMessage{Content: blocks, StopReason: "error"})
	}
}

// runFailedPrefix starts the assistant message added by markRunFailed.
const runFailedPrefix = "[Run failed] "

// invalidToolInputMsg is the tool result for a call whose input was not valid JSON.
const invalidToolInputMsg = "arguments were truncated or invalid JSON, retry"

// steerSkipMsg is the tool result for a call skipped because the user sent a
// steer before it started. It tells the model the call never ran and may be
// called again, so queued work (such as subagents) is re-planned, not lost.
const steerSkipMsg = "not run: the user sent a new message before this call started. Read it, then call this tool again if it is still needed."

// drainSteer does a non-blocking read of the steer channel. If a message is
// available it returns the text. Returns "" when nothing was available.
// Callers are responsible for appending the steer to session history.
func (a *Agent) drainSteer() string {
	ch := a.Frontend.SteerCh()
	if ch == nil {
		return ""
	}
	select {
	case steer := <-ch:
		return steer
	default:
		return ""
	}
}

// AddUserMessage appends text to the history of sess as a user message and
// saves it to the current session file.
func (a *Agent) AddUserMessage(sess *session.Session, text string) {
	sess.History = append(sess.History, common.Message{
		Role:    common.RoleUser,
		Content: []common.Block{{Kind: common.BlockText, Text: text}},
	})
	// The writer encodes later, on its own goroutine, so it gets its own
	// copy of the blocks.
	if w := a.State.Writer(); w != nil {
		w.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: text}}})
	}
}

// deliverSteer adds a message the user typed during the run to the history,
// saves it, and tells the frontend, so the frontend shows the message at the
// point the model reads it.
func (a *Agent) deliverSteer(sess *session.Session, text string) {
	a.AddUserMessage(sess, text)
	a.Frontend.Emit(sess.ID, Event{
		Kind:      EventSteerDelivered,
		SessionID: sess.ID,
		SteerText: text,
	})
}

// dispatchTool runs guard.Check, persists an Approval event, and either
// executes the tool or synthesises a denial result.
//
// It returns (content, isError, elapsed, denied). denied is non-nil only for
// plain denials (not steer or deny-and-continue), signalling that Run should
// return it. A refused call emits EventToolRefused and lets the run continue.
func (a *Agent) dispatchTool(
	ctx context.Context,
	sess *session.Session,
	block common.Block,
) (content string, isError bool, elapsed time.Duration, denied *DeniedError) {
	input := json.RawMessage(block.InputJSON)

	// Guard check.
	dec, err := a.Guard.Check(tools.WithToolUseID(ctx, block.ToolUseID), sess.ID, block.ToolName, input)
	if err != nil {
		return fmt.Sprintf("guard error: %v", err), true, 0, nil
	}

	// Persist approval event.
	if w := a.State.Writer(); w != nil {
		w.Emit(session.Approval{
			ToolUseID:    block.ToolUseID,
			Outcome:      dec.Reason,
			SavedPattern: dec.SavedPattern,
			SteerMessage: dec.SteerMessage,
		})
	}

	if !dec.Allow {
		if dec.Refused {
			a.Frontend.Emit(sess.ID, Event{
				Kind:       EventToolRefused,
				SessionID:  sess.ID,
				ToolCallID: block.ToolUseID,
				ToolName:   block.ToolName,
				Summary:    dec.Summary,
				ErrMessage: dec.DenyInfo,
			})
		}
		if dec.DenyInfo != "" {
			return dec.DenyInfo, true, 0, nil
		}
		if dec.SteerMessage != "" {
			return dec.SteerMessage, true, 0, nil
		}
		return "Tool call denied by user.", true, 0, &DeniedError{Tool: block.ToolName, Summary: dec.Summary}
	}

	// Allowed: look up and execute.
	tool, ok := a.Tools.Get(block.ToolName)
	if !ok {
		return fmt.Sprintf("unknown tool: %s", block.ToolName), true, 0, nil
	}

	execCtx := tools.WithToolUseID(ctx, block.ToolUseID)
	if dec.SudoPassword != "" {
		execCtx = tools.WithSudoPassword(execCtx, dec.SudoPassword)
	}

	a.Frontend.Emit(sess.ID, Event{
		Kind:       EventToolStarted,
		SessionID:  sess.ID,
		ToolCallID: block.ToolUseID,
		ToolName:   block.ToolName,
		InputJSON:  block.InputJSON,
	})

	start := time.Now()
	res, execErr := safeExecute(execCtx, tool, input)
	elapsed = time.Since(start)
	if execErr != nil {
		slog.Debug("tool execution error", "tool", block.ToolName, "err", execErr)
	}
	return res.Content, res.IsError, elapsed, nil
}

// safeExecute calls tool.Execute and recovers from any panic, returning an
// IsError result rather than crashing the agent loop.
func safeExecute(
	ctx context.Context,
	tool tools.Tool,
	input json.RawMessage,
) (result tools.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("tool panicked",
				"tool", tool.Name(),
				"panic", r,
				"stack", string(debug.Stack()),
			)
			result = tools.Result{
				IsError: true,
				Content: fmt.Sprintf("tool panicked: %v", r),
			}
			err = nil
		}
	}()
	return tool.Execute(ctx, input)
}

// recordToolResult persists a tool result, emits it to the frontend, and
// returns the block to append to the RoleTool message.
func (a *Agent) recordToolResult(sess *session.Session, toolUseID, content string, isError bool, elapsed time.Duration) common.Block {
	if w := a.State.Writer(); w != nil {
		w.Emit(session.ToolResult{
			ToolUseID: toolUseID,
			Content:   content,
			IsError:   isError,
			Dir:       shellDir(sess),
		})
	}

	a.Frontend.Emit(sess.ID, Event{
		Kind:       EventToolResult,
		SessionID:  sess.ID,
		ToolCallID: toolUseID,
		Result: &ToolResult{
			ToolUseID: toolUseID,
			Content:   content,
			IsError:   isError,
			Duration:  elapsed,
		},
	})

	return common.Block{
		Kind:       common.BlockToolResult,
		ToolUseID:  toolUseID,
		ResultText: content,
		IsError:    isError,
	}
}

// shellDir returns the session's shell folder for the session log, or ""
// when it is the project folder.
func shellDir(sess *session.Session) string {
	if d := sess.Dir(); d != sess.CWD() {
		return d
	}
	return ""
}
