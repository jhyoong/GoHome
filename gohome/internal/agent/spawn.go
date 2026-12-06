package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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
	// Fetch the parent session from State.
	parent := a.State.Session()

	// Defensive depth check: subagents may not spawn further subagents.
	if parent != nil && parent.Depth >= 1 {
		return "", true, fmt.Errorf("subagent (depth %d) cannot spawn another subagent", parent.Depth)
	}

	// Fallback: create a minimal parent placeholder (should not occur in normal use).
	if parent == nil {
		parent = session.NewSession("", ".", "", "")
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

	// The child uses the parent's active model settings.
	ms := a.State.ModelSettings()
	child := session.NewSession(childID, parent.CWD(), ms.Name, ms.ConfigName)
	child.Depth = 1
	child.ParentID = parent.ID
	child.ParentToolUseID = tools.ToolUseIDFrom(ctx)

	// Open a JSONL writer for the child session.
	path := session.SessionPath(a.Home, parent.CWD(), childID, time.Now().UTC())
	cw, err := session.OpenWriter(path)
	if err != nil {
		return "", true, fmt.Errorf("spawn: open child writer: %w", err)
	}

	// Write the child session start event. The system prompt is saved only
	// when the model supplied one, so a resume can reuse it.
	cw.Emit(session.SessionStart{
		ID:              childID,
		ParentID:        parent.ID,
		ParentToolUseID: child.ParentToolUseID,
		CWD:             parent.CWD(),
		Model:           ms.Name,
		ModelConfig:     ms.ConfigName,
		Depth:           1,
		StartedAt:       child.StartedAt,
		SystemPrompt:    systemPrompt,
	})

	// A given system prompt replaces only the identity section.
	return a.runChild(ctx, parent, child, cw, ms, a.Prompt.WithIdentity(systemPrompt), task, false)
}

// resumeChild loads the earlier child resumeID of parent from disk, adds task
// to its history and runs it again, appending to the same file.
func (a *Agent) resumeChild(ctx context.Context, parent *session.Session, task, resumeID string) (string, bool, error) {
	listings, err := session.ListChildren(a.Home, parent.CWD(), parent.ID)
	if err != nil {
		return "", true, fmt.Errorf("resume subagent %q: %w", resumeID, err)
	}
	path := ""
	for _, l := range listings {
		if l.ID == resumeID {
			path = l.Path
		}
	}
	if path == "" {
		return "", true, fmt.Errorf("subagent %q is not a subagent of this session", resumeID)
	}

	child, history, err := session.Load(path)
	if err != nil {
		return "", true, fmt.Errorf("resume subagent %q: %w", resumeID, err)
	}
	child.History = history
	child.Depth = 1
	child.ParentID = parent.ID
	child.ParentToolUseID = tools.ToolUseIDFrom(ctx)
	child.ParentToolUseIDs = append(child.ParentToolUseIDs, child.ParentToolUseID)

	cw, err := session.OpenWriter(path)
	if err != nil {
		return "", true, fmt.Errorf("resume subagent %q: open child writer: %w", resumeID, err)
	}
	cw.Emit(session.SubagentResumed{ParentToolUseID: child.ParentToolUseID})

	// The child runs on the parent's current model. Record a switch so a
	// later load of the child file shows the model it last used.
	ms := a.State.ModelSettings()
	if child.Model != ms.Name || child.ModelConfig != ms.ConfigName {
		cw.Emit(session.ModelChange{Model: ms.Name, ModelConfig: ms.ConfigName})
	}

	return a.runChild(ctx, parent, child, cw, ms, a.Prompt.WithIdentity(child.SystemPrompt), task, true)
}

// runChild appends task to the child's history, runs the child agent and
// builds the result text. It closes cw. resumed marks the parent's
// subagent_spawn line as a resume.
func (a *Agent) runChild(ctx context.Context, parent, child *session.Session, cw *session.Writer,
	ms ModelSettings, prompt sysprompt.Prompt, task string, resumed bool) (string, bool, error) {
	childID := child.ID

	// Add the task as the child's next user message.
	taskMsg := common.Message{
		Role: common.RoleUser,
		Content: []common.Block{
			{Kind: common.BlockText, Text: task},
		},
	}
	child.History = append(child.History, taskMsg)
	cw.Emit(session.UserMessage{Content: taskMsg.Content})
	// start marks where this run's messages begin, so the result text never
	// quotes a reply from an earlier run of a resumed child.
	start := len(child.History)

	// Build the child Agent (shares Guard / Frontend with parent). The child
	// never reads the parent's steer channel. If the frontend can steer
	// subagents (ChildSteerer), the child reads that channel instead.
	var childFE Frontend = noSteerFrontend{a.Frontend}
	var childSteer <-chan string
	if cs, ok := a.Frontend.(ChildSteerer); ok {
		childSteer = cs.ChildSteerCh()
		childFE = childSteerFrontend{Frontend: a.Frontend, steer: childSteer}
	}
	childState := NewSessionState(child, cw, a.State.Client())
	childState.SetModelSettings(ms)
	childAgent := &Agent{
		Tools:         a.Tools.Without("subagent"),
		Guard:         a.Guard,
		Frontend:      childFE,
		State:         childState,
		Prompt:        prompt,
		CompactCfg:    a.CompactCfg,
		CompactPrompt: a.CompactPrompt,
		Home:          a.Home,
	}

	// Notify the frontend that a new child session has started. The parent
	// session ID and tool_use ID let it link the child to the exact entry.
	a.Frontend.Emit(childID, Event{
		Kind:            EventSessionStarted,
		SessionID:       childID,
		ParentSessionID: parent.ID,
		ToolCallID:      child.ParentToolUseID,
	})

	// Persist spawn marker on the PARENT writer (ToolUseID left empty for v1;
	// linkage is via ChildID + child.ParentID).
	if w := a.State.Writer(); w != nil {
		w.Emit(session.SubagentSpawn{
			ChildID: childID,
			Task:    task,
			Resumed: resumed,
		})
	}

	// Run the child agent.
	runErr := childAgent.Run(ctx, child)

	// A steer sent after the child's last steer check must not reach the
	// next child. Drop it: the frontend still shows it as pending and gives
	// it back to the user when the child's session ends.
	if childSteer != nil {
		select {
		case <-childSteer:
		default:
		}
	}

	// Determine end reason before emitting.
	endReason := "done"
	if errors.Is(runErr, context.Canceled) || ctx.Err() != nil {
		endReason = "cancelled"
	} else if runErr != nil {
		if errors.Is(runErr, ErrToolDenied) {
			endReason = "stopped"
		} else {
			endReason = "error"
		}
	}

	a.Frontend.Emit(childID, Event{
		Kind:      EventSessionEnded,
		SessionID: childID,
		EndReason: endReason,
	})

	// Determine whether the run ended in error.
	isError := runErr != nil && endReason != "stopped"

	// Emit session_end on the child writer.
	cw.Emit(session.SessionEnd{Reason: endReason})

	// Persist done marker on the PARENT writer.
	if w := a.State.Writer(); w != nil {
		w.Emit(session.SubagentDone{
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

	hint := fmt.Sprintf("To continue this subagent, call subagent with resume_id=%q and a new task.", childID)
	switch endReason {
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
			childID, tool, summary, lastReplyOrNone(runHist), hint), false, nil
	case "error":
		return fmt.Sprintf("Subagent %s failed: %v\nLast reply from the subagent:\n%s\n%s",
			childID, runErr, lastReplyOrNone(runHist), hint), true, nil
	}

	text := lastTextIn(runHist)
	if text == "" {
		text = "(no text reply)"
	}
	return fmt.Sprintf("%s\n\n[subagent %s. To continue it, call subagent with resume_id=%q and a new task.]",
		text, childID, childID), false, nil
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

// noSteerFrontend wraps a Frontend so SteerCh returns nil. Child agents use
// it so they never read steers meant for the parent.
type noSteerFrontend struct {
	Frontend
}

// SteerCh returns nil: a child agent has no steer channel.
func (noSteerFrontend) SteerCh() <-chan string { return nil }

// childSteerFrontend wraps a Frontend so SteerCh returns the subagent
// steer channel instead of the parent's.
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
