package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// Run drives the full agentic loop: it repeatedly calls Turn and dispatches
// tool calls until the LLM stops requesting tools or the context is cancelled.
// It returns a *ParkedError when the run stopped at a call that waits for the
// user's approval.
//
// Session context is injected into ctx so that tools can access session state.
func (a *Agent) Run(ctx context.Context, sess *session.Session) error {
	return a.run(ctx, sess, nil)
}

// ResumeParked carries on a parked run (sess.Parked) from the call it stopped
// at, then goes on like Run. Nothing is sent to the LLM before that call and
// the later ones of the same message have a result (ADR-010).
func (a *Agent) ResumeParked(ctx context.Context, sess *session.Session) error {
	// The user message of the parked run was not added by this run, so a user
	// cancel is recorded (ADR-027) and never cuts the history (ADR-029).
	a.mark = runMark{}
	if sess.Parked == nil {
		// The frontend waits for the end of the run it asked for.
		a.emit(sess.ID, Event{Kind: EventRunDone})
		return errors.New("the session has no parked tool call")
	}
	return a.run(ctx, sess, sess.Parked)
}

// run is the loop of Run and ResumeParked. With resume set, the first round
// skips the request and works on the open tool calls of the last assistant
// message, from the parked one on.
func (a *Agent) run(ctx context.Context, sess *session.Session, resume *session.Parked) error {
	a.State.MarkBusy()
	// Idle before RunDone: the TUI allows /new and /resume only after
	// RunDone, so their swap then applies at once and is never queued
	// behind this run (follow-up 71). Deferred calls run in reverse order.
	defer a.emit(sess.ID, Event{Kind: EventRunDone})
	defer a.State.MarkIdle()

	// Inject session into ctx so tools can call tools.SessionFrom(ctx).
	tctx := tools.WithSession(ctx, sess)

	// A cancelled run leaves no request unanswered (follow-up 69). After a
	// cancel mid-reply Turn has already done this, and the call does nothing.
	// A parked run stays open, also when a cancel comes right after the park.
	parked := false
	defer func() {
		if ctx.Err() != nil && !parked {
			a.endCancelled(ctx, sess, "")
		}
	}()

	for {
		var toolUseBlocks, resultBlocks []common.Block
		first := 0 // index of the first call to dispatch
		var err error
		if resume != nil {
			toolUseBlocks, resultBlocks, first, err = takeParkedCalls(sess, resume.ToolUseID)
		} else {
			toolUseBlocks, err = a.request(tctx, sess)
		}
		if err != nil {
			return err
		}

		// No tool calls: check for a pending steer before exiting.
		if len(toolUseBlocks) == 0 {
			// A cancel after the turn ended must not start another turn.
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
		// After a steer or a plain deny, the remaining tool calls get synthetic
		// "skipped" results so the RoleTool message has one result per
		// tool_use block (required by the API contract).
		var firstDenied *DeniedError
		var steerText string
		for i := first; i < len(toolUseBlocks); i++ {
			block := toolUseBlocks[i]
			// Check for steering before each tool call (except the first).
			// After a cancel the steer is left on the channel: it was sent
			// for the next run, and this run would drop it (follow-up 70).
			if i > first && steerText == "" && ctx.Err() == nil {
				steerText = a.drainSteer()
			}

			// A call that is not run still gets an error result, so the
			// history stays valid.
			skip := ""
			switch {
			case ctx.Err() != nil: // cancelled during the turn or an earlier call
				skip = cancelSkipMsg
			case firstDenied != nil: // the run ends after this message (ADR-009)
				skip = denySkipMsg
			case steerText != "":
				skip = steerSkipMsg
			case block.InvalidInput: // never sent through the guard or the tool
				skip = invalidToolInputMsg
			}

			var res tools.Result
			var elapsed time.Duration
			if skip != "" {
				res = errorResult(skip)
			} else {
				var denied *DeniedError
				var park *ParkedError
				if resume != nil && i == first && resume.ChildID != "" {
					res, elapsed, park = a.dispatchParkedChild(tctx, sess, block, resume.ChildID)
				} else {
					res, elapsed, denied, park = a.dispatchTool(tctx, sess, block)
				}
				switch {
				case park != nil && ctx.Err() == nil:
					parked = true
					a.park(sess, resultBlocks, park)
					return park
				case park != nil: // cancelled while it parked: the cancel wins
					res = errorResult(cancelSkipMsg)
				case denied != nil:
					firstDenied = denied
				}
			}
			resultBlocks = append(resultBlocks, a.recordToolResult(sess, block.ToolUseID, res, elapsed))
			sess.Parked = nil // a parked call has its result now
		}
		resume = nil
		appendResults(sess, resultBlocks)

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
			a.emit(sess.ID, Event{
				Kind: EventToolDenied,
			})
			return firstDenied
		}
	}
}

// request sends the history to the LLM, compacting it first when it is too
// large, and returns the tool calls of the reply. After a failed turn it
// records the failure in the history.
func (a *Agent) request(ctx context.Context, sess *session.Session) ([]common.Block, error) {
	// Compact before the request if it would pass the threshold. This
	// also catches large tool results added since the last request.
	a.compactIfLarge(ctx, sess)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	a.emit(sess.ID, Event{
		Kind: EventSending,
	})
	usage, err := a.Turn(ctx, sess)
	if err != nil {
		if ctx.Err() != nil {
			a.emit(sess.ID, Event{
				Kind:       EventTurnDone,
				StopReason: "cancelled",
			})
			return nil, ctx.Err()
		}
		a.markRunFailed(sess, err)
		return nil, err
	}

	if usage != nil {
		a.markSize(sess, *usage)
	}
	return toolCalls(sess.History), nil
}

// toolCalls returns the tool_use blocks of the last message of hist, or nil
// when it is not an assistant message.
func toolCalls(hist []common.Message) []common.Block {
	if len(hist) == 0 || hist[len(hist)-1].Role != common.RoleAssistant {
		return nil
	}
	var calls []common.Block
	for _, b := range hist[len(hist)-1].Content {
		if b.Kind == common.BlockToolUse {
			calls = append(calls, b)
		}
	}
	return calls
}

// takeParkedCalls returns the tool calls of the parked message, the results
// saved for the calls before the parked one, and the index of the parked call
// id. The message with the saved results is taken out of the history: run adds
// it again with the other results.
func takeParkedCalls(sess *session.Session, id string) (calls, results []common.Block, first int, err error) {
	hist := sess.History
	if n := len(hist); n > 0 && hist[n-1].Role == common.RoleTool {
		// Clipped, so appending does not write into the loaded messages.
		results = slices.Clip(hist[n-1].Content)
		hist = slices.Clip(hist[:n-1])
	}
	calls = toolCalls(hist)
	first = slices.IndexFunc(calls, func(b common.Block) bool { return b.ToolUseID == id })
	if first < 0 {
		return nil, nil, 0, fmt.Errorf("the parked tool call %s is not in the last reply", id)
	}
	sess.History = hist
	return calls, results, first, nil
}

// appendResults adds the results of one assistant message to the history as a
// single RoleTool message.
func appendResults(sess *session.Session, results []common.Block) {
	if len(results) > 0 {
		sess.History = append(sess.History, common.Message{Role: common.RoleTool, Content: results})
	}
}

// park ends a run at the call named in p. The calls before it have their
// results; the call and the later ones get none, so ResumeParked can carry on
// from it.
func (a *Agent) park(sess *session.Session, results []common.Block, p *ParkedError) {
	appendResults(sess, results)
	ev := session.Parked{ToolUseID: p.ToolUseID, ChildID: p.ChildID}
	a.save(ev)
	sess.Parked = &ev
}

// markRunFailed appends and persists an assistant message saying the run
// failed, so the last message is not left unanswered: the user sees it on
// resume, the model sees it on the next turn, and roles still alternate.
// Turn only fails before it appends an assistant message, so the history
// ends with a user or tool message here.
func (a *Agent) markRunFailed(sess *session.Session, err error) {
	blocks := []common.Block{{Kind: common.BlockText, Text: runFailedPrefix + err.Error()}}
	sess.History = append(sess.History, common.Message{Role: common.RoleAssistant, Content: blocks})
	a.save(session.AssistantMessage{Content: blocks, StopReason: "error"})
}

// runFailedPrefix starts the assistant message added by markRunFailed.
const runFailedPrefix = "[Run failed] "

// markCancelled appends and persists an assistant message for a cancelled
// run: the text streamed so far (partial, may be empty), then
// cancelledMarker. It does nothing when the history is empty or already ends
// with an assistant message. Without it, the next user message is joined to
// the unanswered one (joinUserMessages), and the model answers the
// cancelled request too, a re-send that ADR-010 rules out.
func (a *Agent) markCancelled(sess *session.Session, partial string) {
	if n := len(sess.History); n == 0 || sess.History[n-1].Role == common.RoleAssistant {
		return
	}
	text := cancelledMarker
	if partial != "" {
		text = partial + "\n\n" + cancelledMarker
	}
	blocks := []common.Block{{Kind: common.BlockText, Text: text}}
	sess.History = append(sess.History, common.Message{Role: common.RoleAssistant, Content: blocks})
	a.save(session.AssistantMessage{Content: blocks, StopReason: "cancelled"})
}

// runMark is where the user message of a run starts, so cutRun can remove
// the run. AddUserMessage sets it; a subagent never has one.
type runMark struct {
	set bool
	// blocked is set when a tool ran, a compaction ran, or a steer or a
	// message typed in an approval prompt was delivered in the run: it is
	// then never cut.
	blocked bool
	cut     bool // the run was already removed
	histLen int
	// writer is the session file's writer and fileLen the file length, or
	// -1 when it is not known.
	writer  *session.Writer
	fileLen int64
	size    sizeMark
	text    string
}

// markRun records the state before the user message text is added.
func (a *Agent) markRun(sess *session.Session, text string) {
	a.mark = runMark{
		set:     true,
		histLen: len(sess.History),
		writer:  a.State.Writer(),
		fileLen: -1,
		size:    a.sizeMark,
		text:    text,
	}
	if a.mark.writer != nil {
		a.mark.fileLen = a.mark.writer.Len()
	}
}

// endCancelled ends a cancelled run. When the user cancelled it in the TUI
// and nothing happened outside the conversation yet, the run is removed
// (cutRun, ADR-029). Otherwise it is recorded as cancelled (markCancelled,
// ADR-027). It does nothing for a run that was already removed.
func (a *Agent) endCancelled(ctx context.Context, sess *session.Session, partial string) {
	if a.mark.cut {
		return
	}
	if a.mark.set && !a.mark.blocked && errors.Is(context.Cause(ctx), ErrUserCancel) {
		a.cutRun(sess)
		return
	}
	a.markCancelled(sess, partial)
}

// cutRun removes the current run from the history and the session file, from
// its user message on, and tells the frontend with EventRewound.
func (a *Agent) cutRun(sess *session.Session) {
	a.mark.cut = true
	sess.History = sess.History[:a.mark.histLen]
	if a.mark.fileLen >= 0 {
		a.mark.writer.Truncate(a.mark.fileLen)
	}
	a.sizeMark = a.mark.size
	a.emit(sess.ID, Event{Kind: EventRewound, RewoundText: a.mark.text})
}

// cancelledMarker ends the assistant message added by markCancelled.
const cancelledMarker = "[Cancelled by the user]"

// invalidToolInputMsg is the tool result for a call whose input was not valid JSON.
const invalidToolInputMsg = "arguments were truncated or invalid JSON, retry"

// cancelSkipMsg is the tool result for a call not started because the run was
// cancelled.
const cancelSkipMsg = "skipped: cancelled"

// steerSkipMsg is the tool result for a call skipped because the user sent a
// steer before it started. It tells the model the call never ran and may be
// called again, so queued work (such as subagents) is re-planned, not lost.
const steerSkipMsg = "not run: the user sent a new message before this call started. Read it, then call this tool again if it is still needed."

// denySkipMsg is the tool result for a call skipped because the user denied
// an earlier call of the same message and stopped the run (ADR-009).
const denySkipMsg = "skipped: the user denied an earlier call in this message and stopped the run."

// drainSteer does a non-blocking read of the steer channel. If a message is
// available it returns the text. Returns "" when nothing was available.
// Callers are responsible for appending the steer to session history.
func (a *Agent) drainSteer() string {
	select {
	case steer := <-a.Frontend.SteerCh():
		return steer
	default:
		return ""
	}
}

// AddUserMessage adds in to the history of sess as a user message, with the
// images it names attached, and saves it to the current session file. It
// emits EventUserImages when images were attached. The message starts a run:
// a user cancel before anything happens removes it again (endCancelled).
func (a *Agent) AddUserMessage(sess *session.Session, in UserInput) {
	a.markRun(sess, in.Text)
	refs := a.addUserMessage(sess, in)
	if len(refs) > 0 {
		a.emit(sess.ID, Event{Kind: EventUserImages, Images: refs})
	}
}

// addUserMessage attaches the images of in and adds the message, without
// telling the frontend about the images. The images are in.Images, saved
// without a second decode, followed by the image paths named in in.Text
// (relative to the project folder), without duplicates. An image that cannot
// be processed is shown as a notice and left out; the message is still added.
// When the first word of the text is /<skill-name>, the skill text is added as
// a block before the message (a skill that cannot be loaded gives a notice).
func (a *Agent) addUserMessage(sess *session.Session, in UserInput) []common.ImageRef {
	var refs []common.ImageRef
	dir := sess.ImageDir()
	seen := map[string]bool{}
	// attach makes src absolute and, unless it was seen, calls save with it.
	attach := func(src string, save func(abs string) (common.ImageRef, error)) {
		if abs, err := filepath.Abs(src); err == nil {
			src = abs
		}
		if seen[src] {
			return
		}
		seen[src] = true
		ref, err := save(src)
		if err != nil {
			a.notice(sess.ID, fmt.Sprintf("Could not attach image %s: %v", src, err))
			return
		}
		refs = append(refs, ref)
	}
	for _, p := range in.Images {
		attach(p.Source(), func(string) (common.ImageRef, error) { return p.Save(dir) })
	}
	home, _ := os.UserHomeDir() // "" when unknown
	for _, p := range imgpkg.FindPaths(in.Text, sess.CWD(), home) {
		attach(p, func(abs string) (common.ImageRef, error) { return imgpkg.Process(abs, dir) })
	}
	blocks := userBlocks(in.Text, refs)
	if name, loaded, ok, err := a.Skills.Expand(in.Text); ok {
		if err != nil {
			a.notice(sess.ID, "Skill "+name+" could not be loaded: "+err.Error()+". The message was sent without it.")
		} else {
			skill := common.Block{Kind: common.BlockText, Text: skills.MarkBlock(skills.UserMarker, name, loaded)}
			blocks = append([]common.Block{skill}, blocks...)
		}
	}
	a.appendUserMessage(sess, blocks)
	return refs
}

// userBlocks returns a text block holding text, then one image block per ref.
// Empty text with images gets no text block, because the Anthropic API
// rejects an empty text block.
func userBlocks(text string, refs []common.ImageRef) []common.Block {
	var blocks []common.Block
	if text != "" || len(refs) == 0 {
		blocks = append(blocks, common.Block{Kind: common.BlockText, Text: text})
	}
	for _, ref := range refs {
		blocks = append(blocks, common.Block{Kind: common.BlockImage, Images: []common.ImageRef{ref}})
	}
	return blocks
}

// appendUserMessage adds a user message holding blocks to the history of sess
// and saves it to the current session file.
func (a *Agent) appendUserMessage(sess *session.Session, blocks []common.Block) {
	sess.History = append(sess.History, common.Message{Role: common.RoleUser, Content: blocks})
	// The writer encodes later, on its own goroutine, so it gets its own
	// copy of the blocks.
	a.save(session.UserMessage{Content: slices.Clone(blocks)})
}

// joinUserMessages returns msgs with each run of user messages in a row
// joined into one message, for a request: some local chat templates reject
// two user messages in a row. The history can hold them when a run ends
// before the model answers, for example a steer read just before a deny and
// stop, or a cancel before the reply. msgs is not changed.
func joinUserMessages(msgs []common.Message) []common.Message {
	out := make([]common.Message, 0, len(msgs))
	for _, m := range msgs {
		if n := len(out); n > 0 && m.Role == common.RoleUser && out[n-1].Role == common.RoleUser {
			out[n-1].Content = slices.Concat(out[n-1].Content, m.Content)
			continue
		}
		out = append(out, m)
	}
	return out
}

// deliverSteer adds a message the user typed during the run to the history,
// saves it, and tells the frontend, so the frontend shows the message (and
// its images) at the point the model reads it.
func (a *Agent) deliverSteer(sess *session.Session, text string) {
	a.mark.blocked = true
	refs := a.addUserMessage(sess, UserInput{Text: text})
	a.emit(sess.ID, Event{
		Kind:      EventSteerDelivered,
		SteerText: text,
		Images:    refs,
	})
}

// dispatchTool runs guard.Check, persists an Approval event, and either
// executes the tool or synthesises a denial result.
//
// It returns (result, elapsed, denied, parked). denied is non-nil only for
// plain denials (not steer or deny-and-continue) and for a tool that returns
// tools.ErrStopRun (a dismissed question), signalling that Run should
// skip the remaining calls of the message and return it. A refused call
// emits EventToolRefused and lets the run continue. parked is non-nil when the
// call, or a call of its subagent, waits for the user: there is no result then,
// and Run ends.
func (a *Agent) dispatchTool(
	ctx context.Context,
	sess *session.Session,
	block common.Block,
) (res tools.Result, elapsed time.Duration, denied *DeniedError, parked *ParkedError) {
	input := json.RawMessage(block.InputJSON)

	ctx = tools.WithSessionID(tools.WithToolUseID(ctx, block.ToolUseID), sess.ID)

	dec, err := a.Guard.Check(ctx, sess.ID, block.ToolName, input)
	if errors.Is(err, guard.ErrParked) {
		return tools.Result{}, 0, nil, &ParkedError{ToolUseID: block.ToolUseID}
	}
	if err != nil {
		return errorResult(fmt.Sprintf("guard error: %v", err)), 0, nil, nil
	}

	a.save(session.Approval{
		ToolUseID:    block.ToolUseID,
		Outcome:      dec.Reason,
		SavedPattern: dec.SavedPattern,
		SteerMessage: dec.SteerMessage,
	})

	if !dec.Allow {
		if dec.Refused {
			a.emit(sess.ID, Event{
				Kind:       EventToolRefused,
				ToolCallID: block.ToolUseID,
				ToolName:   block.ToolName,
				Summary:    dec.Summary,
				ErrMessage: dec.DenyInfo,
			})
		}
		if dec.DenyInfo != "" {
			return errorResult(dec.DenyInfo), 0, nil, nil
		}
		if dec.SteerMessage != "" {
			a.mark.blocked = true // the user's message reaches the model
			return errorResult(dec.SteerMessage), 0, nil, nil
		}
		return errorResult("Tool call denied by user."), 0, &DeniedError{Tool: block.ToolName, Summary: dec.Summary}, nil
	}

	tool, ok := a.Tools.Get(block.ToolName)
	if !ok {
		return errorResult(fmt.Sprintf("unknown tool: %s", block.ToolName)), 0, nil, nil
	}

	if dec.SudoPassword != "" {
		ctx = tools.WithSudoPassword(ctx, dec.SudoPassword)
	}

	a.mark.blocked = true
	stopped := false
	res, elapsed, parked = a.executeCall(sess, block, func() (tools.Result, error) {
		res, err := tool.Execute(ctx, input)
		stopped = errors.Is(err, tools.ErrStopRun)
		return res, err
	})
	if stopped {
		denied = &DeniedError{Tool: block.ToolName, Summary: dec.Summary}
	}
	return res, elapsed, denied, parked
}

// executeCall runs execute for the allowed call block, tells the frontend that
// it started, and times it. parked is non-nil when the call, or a call of its
// subagent, waits for the user: there is no result then.
func (a *Agent) executeCall(sess *session.Session, block common.Block, execute func() (tools.Result, error)) (res tools.Result, elapsed time.Duration, parked *ParkedError) {
	a.emit(sess.ID, Event{
		Kind:       EventToolStarted,
		ToolCallID: block.ToolUseID,
		ToolName:   block.ToolName,
		InputJSON:  block.InputJSON,
	})

	start := time.Now()
	res, err := safeExecute(block.ToolName, execute)
	elapsed = time.Since(start)
	var child *ParkedError
	if errors.As(err, &child) {
		return tools.Result{}, elapsed, &ParkedError{ToolUseID: block.ToolUseID, ChildID: child.ChildID}
	}
	if errors.Is(err, tools.ErrParked) {
		return tools.Result{}, elapsed, &ParkedError{ToolUseID: block.ToolUseID}
	}
	if err != nil {
		slog.Debug("tool execution error", "tool", block.ToolName, "err", err)
	}
	return res, elapsed, nil
}

// errorResult returns an error result holding content.
func errorResult(content string) tools.Result {
	return tools.Result{Content: content, IsError: true}
}

// safeExecute calls execute, which runs a call of the tool name, and recovers
// from any panic, returning an IsError result rather than crashing the agent
// loop.
func safeExecute(name string, execute func() (tools.Result, error)) (result tools.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("tool panicked",
				"tool", name,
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
	return execute()
}

// recordToolResult persists a tool result with its images, emits it to the
// frontend, and returns the block to append to the RoleTool message.
func (a *Agent) recordToolResult(sess *session.Session, toolUseID string, res tools.Result, elapsed time.Duration) common.Block {
	a.save(session.ToolResult{
		ToolUseID: toolUseID,
		Content:   res.Content,
		IsError:   res.IsError,
		Dir:       shellDir(sess),
		Images:    slices.Clone(res.Images),
	})

	a.emit(sess.ID, Event{
		Kind:       EventToolResult,
		ToolCallID: toolUseID,
		Result: &ToolResult{
			ToolUseID: toolUseID,
			Content:   res.Content,
			IsError:   res.IsError,
			Duration:  elapsed,
		},
	})

	return common.Block{
		Kind:       common.BlockToolResult,
		ToolUseID:  toolUseID,
		ResultText: res.Content,
		IsError:    res.IsError,
		Images:     res.Images,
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
