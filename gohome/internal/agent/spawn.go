package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func (a *Agent) Spawn(ctx context.Context, task, systemPrompt, resumeID string) (string, bool, error) {
	parent := a.State.Session()

	if parent.Depth >= 1 {
		return "", true, fmt.Errorf("subagent (depth %d) cannot spawn another subagent", parent.Depth)
	}

	if resumeID != "" {
		return a.resumeChild(ctx, parent, task, resumeID)
	}
	return a.spawnChild(ctx, parent, task, systemPrompt)
}

func (a *Agent) spawnChild(ctx context.Context, parent *session.Session, task, systemPrompt string) (string, bool, error) {
	if existing, err := session.ListChildren(a.Home, parent.CWD(), parent.ID); err == nil {
		for _, l := range existing {
			parent.NoteSubagentID(l.ID)
		}
	}
	childID := parent.NextSubagentID()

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

	cw.Emit(child.StartEvent())

	return a.runChild(ctx, parent, child, cw, client, ms, task, false)
}

func (a *Agent) resumeChild(ctx context.Context, parent *session.Session, task, resumeID string) (string, bool, error) {
	child, path, err := a.loadChild(parent, resumeID)
	if err != nil {
		return "", true, err
	}
	child.DropPark()
	child.ParentToolUseID = tools.ToolUseIDFrom(ctx)
	child.ParentToolUseIDs = append(child.ParentToolUseIDs, child.ParentToolUseID)

	cw, err := session.OpenWriter(path)
	if err != nil {
		return "", true, fmt.Errorf("resume subagent %q: open child writer: %w", resumeID, err)
	}
	cw.Emit(session.SubagentResumed{ParentToolUseID: child.ParentToolUseID})

	client, ms := a.State.ClientAndModel()

	return a.runChild(ctx, parent, child, cw, client, ms, task, true)
}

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

func (a *Agent) dispatchParkedChild(ctx context.Context, parent *session.Session, block common.Block, childID string) (tools.Result, time.Duration, error) {
	return a.executeCall(parent, block, func() (tools.Result, error) {
		text, isError, err := a.resumeParkedChild(ctx, parent, block, childID)
		if err != nil {
			return errorResult(fmt.Sprintf("subagent: %v", err)), err
		}
		return tools.Result{Content: text, IsError: isError}, nil
	})
}

func (a *Agent) resumeParkedChild(ctx context.Context, parent *session.Session, block common.Block, childID string) (string, bool, error) {
	failed := func(err error, hint string) (string, bool, error) {
		return fmt.Sprintf("Subagent %s could not carry on from the call that waited for the user: %v.%s", childID, err, hint), true, nil
	}
	child, path, err := a.loadChild(parent, childID)
	if err != nil {
		return failed(err, "")
	}
	hint := "\n" + resumeHint(childID)
	if child.Parked == nil {
		return failed(errors.New("it is no longer waiting, and its last call may or may not have run"), hint)
	}
	cw, err := session.OpenWriter(path)
	if err != nil {
		return failed(fmt.Errorf("open child writer: %w", err), hint)
	}
	defer func() { _ = cw.Close() }()
	child.ParentToolUseID = block.ToolUseID

	client, ms := a.State.ClientAndModel()
	childAgent := a.newChildAgent(child, cw, client, ms)
	start := len(child.History)
	for start > 0 && child.History[start-1].Role != common.RoleAssistant {
		start--
	}
	a.emitChildStarted(parent, child)
	runErr := childAgent.ResumeParked(ctx, child)
	return a.childResult(ctx, childAgent, max(start-1, 0), runErr)
}

func (a *Agent) newChildAgent(child *session.Session, cw *session.Writer, client common.Client, ms ModelSettings) *Agent {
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
		Prompt:     a.Prompt.WithIdentity(child.SystemPrompt),
		CompactCfg: a.CompactCfg,
		Home:       a.Home,
		Skills:     a.Skills,
	}
}

func (a *Agent) emitChildStarted(parent, child *session.Session) {
	a.emit(child.ID, Event{
		Kind:            EventSessionStarted,
		ParentSessionID: parent.ID,
		ToolCallID:      child.ParentToolUseID,
	})
}

func (a *Agent) runChild(ctx context.Context, parent, child *session.Session, cw *session.Writer,
	client common.Client, ms ModelSettings, task string, resumed bool) (string, bool, error) {
	childAgent := a.newChildAgent(child, cw, client, ms)

	childAgent.appendUserMessage(child, []common.Block{{Kind: common.BlockText, Text: task}})
	start := len(child.History)

	a.emitChildStarted(parent, child)

	a.save(session.SubagentSpawn{
		ChildID: child.ID,
		Task:    task,
		Resumed: resumed,
	})

	runErr := childAgent.Run(ctx, child)
	return a.childResult(ctx, childAgent, start, runErr)
}

func (a *Agent) childResult(ctx context.Context, childAgent *Agent, start int, runErr error) (string, bool, error) {
	child, cw := childAgent.State.Session(), childAgent.State.Writer()
	childID := child.ID

	childAgent.drainSteer()

	endReason := "done"
	switch {
	case runErr == nil:
	case errors.Is(runErr, tools.ErrParked):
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

	if endReason != "parked" {
		a.save(session.SubagentDone{
			ChildID: childID,
			IsError: isError,
		})
	}

	_ = cw.Close()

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

func resumeHint(childID string) string {
	return fmt.Sprintf("To continue this subagent, call subagent with resume_id=%q and a new task.", childID)
}

const maxReplyBytes = 50000

const maxDetailBytes = 2000

func capReply(text string) string {
	if cut, ok := cutUTF8(text, maxReplyBytes); ok {
		return cut + fmt.Sprintf("\n\n[The reply was cut at %d bytes. Resume the subagent to get the rest.]", maxReplyBytes)
	}
	return text
}

func capDetail(text string) string {
	if cut, ok := cutUTF8(text, maxDetailBytes); ok {
		return cut + fmt.Sprintf("... [cut at %d bytes]", maxDetailBytes)
	}
	return text
}

func cutUTF8(text string, n int) (string, bool) {
	if len(text) <= n {
		return text, false
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n], true
}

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

type childSteerFrontend struct {
	Frontend
	steer <-chan string
}

func (f childSteerFrontend) SteerCh() <-chan string { return f.steer }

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
