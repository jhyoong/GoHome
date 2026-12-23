package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// Spawn creates an isolated child agent for task, runs it to completion, and
// returns the text of the child's final assistant message. When resumeID is
// set, it continues that earlier child of this session instead: task becomes
// the child's next user message and systemPrompt is ignored. A
// non-empty systemPrompt replaces only the identity section of a.Prompt.
//
// It satisfies the tools.SubagentSpawner interface.
//
// Note: SubagentSpawn / SubagentDone events are emitted on the parent session's
// writer (a.State.Writer()). Parent/child linkage is established via the child
// session's ParentID and ParentToolUseID (read from ctx, see
// tools.ToolUseIDFrom) and the ChildID field.
func (a *Agent) Spawn(ctx context.Context, task, systemPrompt, resumeID string) (string, bool, error) {
	parent := a.State.Session()

	// Defensive depth check: subagents may not spawn further subagents.
	if parent.Depth >= 1 {
		return "", true, fmt.Errorf("subagent (depth %d) cannot spawn another subagent", parent.Depth)
	}

	if resumeID != "" {
		return a.resumeChild(ctx, parent, task, resumeID)
	}
	return a.spawnChild(ctx, parent, task, systemPrompt)
}

// spawnChild creates a new child session for task and runs it.
func (a *Agent) spawnChild(ctx context.Context, parent *session.Session, task, systemPrompt string) (string, bool, error) {
	// Generate a unique child ID: "<parentID>-sub-N". Parent IDs are random,
	// so child file names do not collide across runs. Child files already on
	// disk also count: a crash can leave one without a spawn marker.
	if existing, err := session.ListChildren(a.Home, parent.CWD(), parent.ID); err == nil {
		for _, l := range existing {
			parent.NoteSubagentID(l.ID)
		}
	}
	childID := parent.NextSubagentID()

	// The child uses the parent's active client and model settings, read
	// once so a /model switch cannot pair one model's name with another's
	// client.
	client, ms := a.State.ClientAndModel()
	child, path := session.Create(a.Home, childID, parent.CWD(), ms.Name, ms.ConfigName)
	child.Depth = 1
	child.ParentID = parent.ID
	child.ParentToolUseID = tools.ToolUseIDFrom(ctx)
	child.SystemPrompt = systemPrompt

	cw, err := session.OpenWriter(path)
	if err != nil {
		return "", true, fmt.Errorf("spawn: open child writer: %w", err)
	}

	// Write the child session start event. The system prompt is saved only
	// when the model supplied one, so a resume can reuse it.
	cw.Emit(child.StartEvent())

	// A given system prompt replaces only the identity section.
	return a.runChild(ctx, parent, child, cw, client, ms, a.Prompt.WithIdentity(systemPrompt), task, false)
}

// resumeChild loads the earlier child resumeID of parent from disk, adds task
// to its history and runs it again, appending to the same file.
func (a *Agent) resumeChild(ctx context.Context, parent *session.Session, task, resumeID string) (string, bool, error) {
	child, path, err := a.loadChild(parent, resumeID)
	if err != nil {
		return "", true, err
	}
	// The child can still be parked, for example when its parent was cancelled
	// before it carried on. The new task then replaces the parked call.
	child.DropPark()
	child.ParentToolUseID = tools.ToolUseIDFrom(ctx)
	child.ParentToolUseIDs = append(child.ParentToolUseIDs, child.ParentToolUseID)

	cw, err := session.OpenWriter(path)
	if err != nil {
		return "", true, fmt.Errorf("resume subagent %q: open child writer: %w", resumeID, err)
	}
	cw.Emit(session.SubagentResumed{ParentToolUseID: child.ParentToolUseID})

	// The child runs on the parent's current client and model, read as one
	// pair. runChild records a switch (SetModelSettings writes
	// model_change), so a later load of the child file shows the model it
	// last used.
	client, ms := a.State.ClientAndModel()

	return a.runChild(ctx, parent, child, cw, client, ms, a.Prompt.WithIdentity(child.SystemPrompt), task, true)
}

// loadChild loads the subagent id of parent from disk. It returns the child
// and the path of its file.
func (a *Agent) loadChild(parent *session.Session, id string) (*session.Session, string, error) {
	listings, err := session.ListChildren(a.Home, parent.CWD(), parent.ID)
	if err != nil {
		return nil, "", fmt.Errorf("resume subagent %q: %w", id, err)
	}
	path := ""
	for _, l := range listings {
		if l.ID == id {
			path = l.Path
		}
	}
	if path == "" {
		return nil, "", fmt.Errorf("subagent %q is not a subagent of this session", id)
	}
	child, err := session.Load(path)
	if err != nil {
		return nil, "", fmt.Errorf("resume subagent %q: %w", id, err)
	}
	child.Depth = 1
	child.ParentID = parent.ID
	return child, path, nil
}

// dispatchParkedChild carries on the parked subagent childID of the parent's
// subagent call block. The guard does not check that call again: it was
// allowed before the park. parked is non-nil when the child parked again.
func (a *Agent) dispatchParkedChild(ctx context.Context, parent *session.Session, block common.Block, childID string) (res tools.Result, elapsed time.Duration, parked *ParkedError) {
	a.emit(parent.ID, Event{
		Kind:       EventToolStarted,
		ToolCallID: block.ToolUseID,
		ToolName:   block.ToolName,
		InputJSON:  block.InputJSON,
	})
	start := time.Now()
	res, err := safeExecute(block.ToolName, func() (tools.Result, error) {
		text, isError, err := a.resumeParkedChild(ctx, parent, block, childID)
		return tools.Result{Content: text, IsError: isError}, err
	})
	elapsed = time.Since(start)
	if errors.As(err, &parked) {
		return tools.Result{}, elapsed, &ParkedError{ToolUseID: block.ToolUseID, ChildID: parked.ChildID}
	}
	if err != nil {
		return errorResult(fmt.Sprintf("subagent: %v", err)), elapsed, nil
	}
	return res, elapsed, nil
}

// resumeParkedChild loads the parked subagent childID, carries it on from its
// parked call and returns its result like Spawn. When the child cannot carry
// on, the result is an error that says so, so the parent can go on.
func (a *Agent) resumeParkedChild(ctx context.Context, parent *session.Session, block common.Block, childID string) (string, bool, error) {
	failed := func(err error, hint string) (string, bool, error) {
		return fmt.Sprintf("Subagent %s could not carry on from the call that waited for approval: %v.%s", childID, err, hint), true, nil
	}
	child, path, err := a.loadChild(parent, childID)
	if err != nil {
		return failed(err, "")
	}
	hint := "\n" + resumeHint(childID)
	if child.Parked == nil {
		// For example, gohome was killed after the user allowed the call.
		return failed(errors.New("it is no longer waiting, and its last call may or may not have run"), hint)
	}
	cw, err := session.OpenWriter(path)
	if err != nil {
		return failed(fmt.Errorf("open child writer: %w", err), hint)
	}
	// childResult closes it; this covers a panic in the child.
	defer func() { _ = cw.Close() }()
	child.ParentToolUseID = block.ToolUseID

	client, ms := a.State.ClientAndModel()
	childAgent := a.newChildAgent(child, cw, client, ms, a.Prompt.WithIdentity(child.SystemPrompt))
	// The result quotes replies from the parked message on.
	start := len(child.History)
	for start > 0 && child.History[start-1].Role != common.RoleAssistant {
		start--
	}
	a.emitChildStarted(parent, child)
	runErr := childAgent.ResumeParked(ctx, child)
	return a.childResult(ctx, childAgent, max(start-1, 0), runErr)
}

// newChildAgent returns the agent that runs child and writes to cw. It uses
// client and ms for its whole run and shares the guard and the frontend with
// the parent. It never reads the parent's steer channel. If the frontend can
// steer subagents (ChildSteerer), it reads that channel instead; otherwise its
// steer channel is nil.
func (a *Agent) newChildAgent(child *session.Session, cw *session.Writer,
	client common.Client, ms ModelSettings, prompt sysprompt.Prompt) *Agent {
	var childSteer <-chan string
	if cs, ok := a.Frontend.(ChildSteerer); ok {
		childSteer = cs.ChildSteerCh()
	}
	childState := NewSessionState(child, cw, client)
	childState.SetModelSettings(ms)
	return &Agent{
		Tools:      a.Tools.Without("subagent"),
		Guard:      a.Guard,
		Frontend:   childSteerFrontend{Frontend: a.Frontend, steer: childSteer},
		State:      childState,
		Prompt:     prompt,
		CompactCfg: a.CompactCfg,
		Home:       a.Home,
		Skills:     a.Skills,
	}
}

// emitChildStarted tells the frontend that child runs now. The parent session
// ID and tool_use ID let it link the child to the exact entry.
func (a *Agent) emitChildStarted(parent, child *session.Session) {
	a.emit(child.ID, Event{
		Kind:            EventSessionStarted,
		ParentSessionID: parent.ID,
		ToolCallID:      child.ParentToolUseID,
	})
}

// runChild appends task to the child's history, runs the child agent and
// builds the result text. The child uses client and ms for its whole run. It
// closes cw. resumed marks the parent's subagent_spawn line as a resume.
func (a *Agent) runChild(ctx context.Context, parent, child *session.Session, cw *session.Writer,
	client common.Client, ms ModelSettings, prompt sysprompt.Prompt, task string, resumed bool) (string, bool, error) {
	childAgent := a.newChildAgent(child, cw, client, ms, prompt)

	// Add the task as the child's next user message. It stays text: image
	// paths in it are not attached, the child reads them with the read tool.
	// start marks where this run's messages begin, so the result text never
	// quotes a reply from an earlier run of a resumed child.
	childAgent.appendUserMessage(child, []common.Block{{Kind: common.BlockText, Text: task}})
	start := len(child.History)

	a.emitChildStarted(parent, child)

	// Persist the spawn marker on the parent writer. The child file links
	// back to the parent through its own ParentID.
	a.save(session.SubagentSpawn{
		ChildID: child.ID,
		Task:    task,
		Resumed: resumed,
	})

	runErr := childAgent.Run(ctx, child)
	return a.childResult(ctx, childAgent, start, runErr)
}

// childResult ends a child whose run returned runErr: it records the end,
// closes the child's file and returns the result for the parent. The result
// quotes only replies from history index start on. For a child that parked it
// returns a *ParkedError and no result.
func (a *Agent) childResult(ctx context.Context, childAgent *Agent, start int, runErr error) (string, bool, error) {
	child, cw := childAgent.State.Session(), childAgent.State.Writer()
	childID := child.ID

	// A steer sent after the child's last steer check must not reach the
	// next child. Drop it: the frontend still shows it as pending and gives
	// it back to the user when the child's session ends.
	childAgent.drainSteer()

	endReason := "done"
	switch {
	case runErr == nil:
		// Done, even when the context was cancelled after the child
		// finished: its reply is kept.
	case errors.Is(runErr, guard.ErrParked):
		endReason = "parked"
	case errors.Is(runErr, context.Canceled) || ctx.Err() != nil:
		endReason = "cancelled"
	case errors.Is(runErr, ErrToolDenied):
		endReason = "stopped"
	default:
		endReason = "error"
	}

	a.emit(childID, Event{
		Kind:      EventSessionEnded,
		EndReason: endReason,
	})

	isError := runErr != nil && endReason != "stopped"

	cw.Emit(session.SessionEnd{Reason: endReason})

	// A parked child is not done: it carries on later.
	if endReason != "parked" {
		a.save(session.SubagentDone{
			ChildID: childID,
			IsError: isError,
		})
	}

	// Always close the child writer regardless of run outcome.
	_ = cw.Close()

	// A compaction during the run can shorten the history; then use all of it.
	runHist := child.History
	if start <= len(runHist) {
		runHist = runHist[start:]
	}

	hint := resumeHint(childID)
	switch endReason {
	case "parked":
		return "", true, &ParkedError{ChildID: childID}
	case "cancelled":
		return "", true, runErr
	case "stopped":
		var de *DeniedError
		tool, summary := "a tool", ""
		if errors.As(runErr, &de) {
			tool, summary = de.Tool, de.Summary
		}
		return fmt.Sprintf("Subagent %s was stopped: the user denied %s %q. "+
			"This was a user decision, do not retry the same call.\n"+
			"Last reply from the subagent:\n%s\n%s",
			childID, tool, capDetail(summary), capReply(lastReplyOrNone(runHist)), hint), false, nil
	case "error":
		return fmt.Sprintf("Subagent %s failed: %s\nLast reply from the subagent:\n%s\n%s",
			childID, capDetail(runErr.Error()), capReply(lastReplyOrNone(runHist)), hint), true, nil
	}

	text := lastTextIn(runHist)
	if text == "" {
		text = "(no text reply)"
	}
	return fmt.Sprintf("%s\n\n[subagent %s. To continue it, call subagent with resume_id=%q and a new task.]",
		capReply(text), childID, childID), false, nil
}

// resumeHint tells the parent model how to continue the subagent childID.
func resumeHint(childID string) string {
	return fmt.Sprintf("To continue this subagent, call subagent with resume_id=%q and a new task.", childID)
}

// maxReplyBytes caps the subagent reply returned to the parent. It is the
// same as web_fetch's default page text limit.
const maxReplyBytes = 50000

// maxDetailBytes caps the denied call and the error text in a subagent
// result, so the text around the capped reply stays small too.
const maxDetailBytes = 2000

// capReply cuts text to maxReplyBytes at a UTF-8 boundary and adds a note
// when it is longer. The full reply stays in the child's history.
func capReply(text string) string {
	if cut, ok := cutUTF8(text, maxReplyBytes); ok {
		return cut + fmt.Sprintf("\n\n[The reply was cut at %d bytes. Resume the subagent to get the rest.]", maxReplyBytes)
	}
	return text
}

// capDetail cuts text to maxDetailBytes at a UTF-8 boundary and marks the
// cut.
func capDetail(text string) string {
	if cut, ok := cutUTF8(text, maxDetailBytes); ok {
		return cut + fmt.Sprintf("... [cut at %d bytes]", maxDetailBytes)
	}
	return text
}

// cutUTF8 returns text cut to at most n bytes at a UTF-8 boundary, and
// whether it was cut.
func cutUTF8(text string, n int) (string, bool) {
	if len(text) <= n {
		return text, false
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n], true
}

// lastReplyOrNone returns the last assistant text in hist from before a
// failed run, or "(none)" when it has no text.
func lastReplyOrNone(hist []common.Message) string {
	if n := len(hist); n > 0 {
		last := hist[n-1]
		if last.Role == common.RoleAssistant && len(last.Content) > 0 &&
			strings.HasPrefix(last.Content[0].Text, runFailedPrefix) {
			hist = hist[:n-1]
		}
	}
	if text := lastTextIn(hist); text != "" {
		return text
	}
	return "(none)"
}

// childSteerFrontend wraps a Frontend so SteerCh returns the subagent
// steer channel instead of the parent's. A nil channel means the child has
// no steer channel, so it never reads steers meant for the parent.
type childSteerFrontend struct {
	Frontend
	steer <-chan string
}

// SteerCh returns the subagent steer channel.
func (f childSteerFrontend) SteerCh() <-chan string { return f.steer }

// lastTextIn concatenates all BlockText blocks from the last assistant
// message in history. Returns an empty string if there is none.
func lastTextIn(history []common.Message) string {
	for i := len(history) - 1; i >= 0; i-- {
		msg := history[i]
		if msg.Role != common.RoleAssistant {
			continue
		}
		var text string
		for _, b := range msg.Content {
			if b.Kind == common.BlockText {
				text += b.Text
			}
		}
		return text
	}
	return ""
}
