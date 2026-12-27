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

	imgpkg "github.com/jhyoong/GoHome/gohome/internal/image"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func (a *Agent) Run(ctx context.Context, sess *session.Session) error {
	return a.run(ctx, sess, nil)
}

func (a *Agent) ResumeParked(ctx context.Context, sess *session.Session) error {
	a.mark = runMark{}
	if sess.Parked == nil {
		a.endRun(sess)
		return errors.New("the session has no parked tool call")
	}
	return a.run(ctx, sess, sess.Parked)
}

func (a *Agent) RefuseWhileParked(sess *session.Session, in UserInput) error {
	defer a.endRun(sess)
	if !in.Compact {
		a.emit(sess.ID, Event{Kind: EventRewound, RewoundText: in.Text})
	}
	a.emitTurnError(sess.ID, errCallWaits)
	return errCallWaits
}

func (a *Agent) endRun(sess *session.Session) {
	a.State.MarkIdle()
	a.emit(sess.ID, Event{Kind: EventRunDone})
}

func (a *Agent) run(ctx context.Context, sess *session.Session, resume *session.Parked) (runErr error) {
	a.State.MarkBusy()
	defer a.endRun(sess)

	if !a.AllowCdOutsideProject {
		if msg := tools.ResetOutsideDir(sess); msg != "" {
			a.notice(sess.ID, msg)
		}
	}

	ctx = tools.WithSession(ctx, sess)

	defer func() {
		if cancelled := runErr != nil && errors.Is(runErr, ctx.Err()); cancelled {
			a.endCancelled(ctx, sess, "")
		}
	}()

	if resume != nil {
		calls, results, err := takeParkedCalls(sess, resume.ToolUseID)
		if err != nil {
			return err
		}
		if err := a.runCalls(ctx, sess, calls, results, resume.ChildID); err != nil {
			return err
		}
	}

	for {
		calls, err := a.request(ctx, sess)
		if err != nil {
			return err
		}
		if len(calls) > 0 {
			if err := a.runCalls(ctx, sess, calls, nil, ""); err != nil {
				return err
			}
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		steerText := a.drainSteer()
		if steerText == "" {
			return nil
		}
		a.deliverSteer(sess, steerText)
	}
}

func (a *Agent) runCalls(ctx context.Context, sess *session.Session, calls, results []common.Block, parkedChildID string) error {
	var firstDenied *DeniedError
	var steerText string
	for i, block := range calls {
		if staysParked(ctx, sess) {
			return a.park(sess, results, block.ToolUseID, &ParkedError{ChildID: sess.Parked.ChildID})
		}
		if i > 0 && steerText == "" && firstDenied == nil && ctx.Err() == nil {
			steerText = a.drainSteer()
		}

		res, skipped := a.skipCall(ctx, block, firstDenied != nil, steerText != "")
		var elapsed time.Duration
		if !skipped {
			var err error
			if i == 0 && parkedChildID != "" {
				res, elapsed, err = a.dispatchParkedChild(ctx, sess, block, parkedChildID)
			} else {
				res, elapsed, err = a.dispatchTool(ctx, sess, block, results)
			}
			switch {
			case !callStillWaits(err):
				errors.As(err, &firstDenied)
			case ctx.Err() == nil || staysParked(ctx, sess):
				return a.park(sess, results, block.ToolUseID, err)
			default:
				res = skippedResult(common.SkipCancelled, cancelSkipMsg)
			}
		}
		res = capResult(block.ToolName, res, results, a.State.ModelSettings().ContextWindow)
		results = append(results, a.recordToolResult(sess, block.ToolUseID, res, elapsed))
		sess.Parked = nil
	}
	appendResults(sess, results)

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if firstDenied != nil {
		a.emit(sess.ID, Event{Kind: EventToolDenied})
		return firstDenied
	}
	if steerText == "" {
		steerText = a.drainSteer()
	}
	if steerText != "" {
		a.deliverSteer(sess, steerText)
	}
	return nil
}

func (a *Agent) skipCall(ctx context.Context, block common.Block, denied, steered bool) (res tools.Result, skipped bool) {
	switch {
	case ctx.Err() != nil:
		return skippedResult(common.SkipCancelled, cancelSkipMsg), true
	case denied:
		return skippedResult(common.SkipAfterDenied, denySkipMsg), true
	case steered:
		return skippedResult(common.SkipSteered, steerSkipMsg), true
	case block.InvalidInput:
		return errorResult(invalidToolInputMsg), true
	}
	if err := a.Tools.CheckKeys(block.ToolName, json.RawMessage(block.InputJSON)); err != nil {
		return errorResult(fmt.Sprintf(wrongKeyMsg, err)), true
	}
	return tools.Result{}, false
}

func (a *Agent) request(ctx context.Context, sess *session.Session) ([]common.Block, error) {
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

	if usage != nil && usage.InputTokens+usage.CacheReadTokens+usage.CacheWriteTokens > 0 {
		a.markSize(sess, *usage)
	}
	return toolCalls(sess.History), nil
}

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

func takeParkedCalls(sess *session.Session, id string) (calls, results []common.Block, err error) {
	hist := sess.History
	if n := len(hist); n > 0 && hist[n-1].Role == common.RoleTool {
		results = slices.Clip(hist[n-1].Content)
		hist = slices.Clip(hist[:n-1])
	}
	calls = toolCalls(hist)
	first := slices.IndexFunc(calls, func(b common.Block) bool { return b.ToolUseID == id })
	if first < 0 {
		return nil, nil, fmt.Errorf("the parked tool call %s is not in the last reply", id)
	}
	sess.History = hist
	return calls[first:], results, nil
}

func appendResults(sess *session.Session, results []common.Block) {
	if len(results) > 0 {
		sess.History = append(sess.History, common.Message{Role: common.RoleTool, Content: results})
	}
}

func (a *Agent) park(sess *session.Session, results []common.Block, id string, err error) error {
	appendResults(sess, results)
	if errors.Is(err, ErrApprovalNotSaved) {
		a.emitTurnError(sess.ID, err)
		return err
	}
	ev := session.Parked{ToolUseID: id}
	var child *ParkedError
	if errors.As(err, &child) {
		ev.ChildID = child.ChildID
	}
	a.save(ev)
	sess.Parked = &ev
	return &ParkedError{ToolUseID: id, ChildID: ev.ChildID}
}

func staysParked(ctx context.Context, sess *session.Session) bool {
	return sess.Parked != nil && errors.Is(context.Cause(ctx), ErrStopAndPark)
}

func (a *Agent) markRunFailed(sess *session.Session, err error) {
	blocks := []common.Block{{Kind: common.BlockText, Text: runFailedPrefix + err.Error()}}
	a.appendReply(sess, session.AssistantMessage{Content: blocks, StopReason: "error"})
}

func (a *Agent) appendReply(sess *session.Session, msg session.AssistantMessage) {
	sess.History = append(sess.History, common.Message{Role: common.RoleAssistant, Content: msg.Content, StopReason: msg.StopReason})
	a.save(msg)
}

const runFailedPrefix = "[Run failed] "

func (a *Agent) markCancelled(sess *session.Session, partial string) {
	if n := len(sess.History); n == 0 || sess.History[n-1].Role == common.RoleAssistant {
		return
	}
	text := cancelledMarker
	if partial != "" {
		text = partial + "\n\n" + cancelledMarker
	}
	blocks := []common.Block{{Kind: common.BlockText, Text: text}}
	a.appendReply(sess, session.AssistantMessage{Content: blocks, StopReason: "cancelled"})
}

type runMark struct {
	set     bool
	blocked bool
	cut     bool
	histLen int
	writer  *session.Writer
	fileLen int64
	model   ModelSettings
	size    sizeMark
	text    string
}

func (a *Agent) markRun(sess *session.Session, text string) {
	a.mark = runMark{
		set:     true,
		histLen: len(sess.History),
		writer:  a.State.Writer(),
		fileLen: -1,
		model:   a.State.ModelSettings(),
		size:    a.sizeMark,
		text:    text,
	}
	if a.mark.writer != nil {
		a.mark.fileLen = a.mark.writer.Len()
	}
}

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

func (a *Agent) cutRun(sess *session.Session) {
	a.mark.cut = true
	sess.History = sess.History[:a.mark.histLen]
	if a.mark.fileLen >= 0 {
		a.State.cutFile(a.mark.writer, a.mark.fileLen, a.mark.model)
	}
	a.sizeMark = a.mark.size
	a.emit(sess.ID, Event{Kind: EventRewound, RewoundText: a.mark.text})
}

const cancelledMarker = "[Cancelled by the user]"

const invalidToolInputMsg = "arguments were truncated or invalid JSON, retry"

const wrongKeyMsg = "not run: %v. Call the tool again with the exact keys of its schema, each one once."

const cancelSkipMsg = "skipped: cancelled"

const steerSkipMsg = "not run: the user sent a new message before this call started. Read it, then call this tool again if it is still needed."

const denySkipMsg = "skipped: the user denied an earlier call in this message and stopped the run."

func (a *Agent) drainSteer() string {
	select {
	case steer := <-a.Frontend.SteerCh():
		return steer
	default:
		return ""
	}
}

func (a *Agent) AddUserMessage(sess *session.Session, in UserInput) {
	a.markRun(sess, in.Text)
	refs := a.addUserMessage(sess, in)
	if len(refs) > 0 {
		a.emit(sess.ID, Event{Kind: EventUserImages, Images: refs})
	}
}

func (a *Agent) addUserMessage(sess *session.Session, in UserInput) []common.ImageRef {
	var refs []common.ImageRef
	dir := sess.ImageDir()
	seen := map[string]bool{}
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
	home, _ := os.UserHomeDir()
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
			a.notice(sess.ID, skills.LoadedNotice(name))
		}
	}
	a.appendUserMessage(sess, blocks)
	return refs
}

func userBlocks(text string, refs []common.ImageRef) []common.Block {
	var blocks []common.Block
	if !common.IsBlank(text) || len(refs) == 0 {
		blocks = append(blocks, common.Block{Kind: common.BlockText, Text: text})
	}
	for _, ref := range refs {
		blocks = append(blocks, common.Block{Kind: common.BlockImage, Images: []common.ImageRef{ref}})
	}
	return blocks
}

func (a *Agent) appendUserMessage(sess *session.Session, blocks []common.Block) {
	sess.History = append(sess.History, common.Message{Role: common.RoleUser, Content: blocks})
	a.save(session.UserMessage{Content: blocks})
}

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

func (a *Agent) deliverSteer(sess *session.Session, text string) {
	a.mark.blocked = true
	refs := a.addUserMessage(sess, UserInput{Text: text})
	a.emit(sess.ID, Event{
		Kind:      EventSteerDelivered,
		SteerText: text,
		Images:    refs,
	})
}

func (a *Agent) dispatchTool(
	ctx context.Context,
	sess *session.Session,
	block common.Block,
	earlier []common.Block,
) (tools.Result, time.Duration, error) {
	input := json.RawMessage(block.InputJSON)

	tool, ok := a.Tools.Get(block.ToolName)
	if !ok {
		return errorResult(fmt.Sprintf("unknown tool: %s", block.ToolName)), 0, nil
	}

	ctx = tools.WithSessionID(tools.WithToolUseID(ctx, block.ToolUseID), sess.ID)
	ctx = tools.WithSkillTextShown(ctx, skillTextShown(sess.History, earlier))

	dec, err := a.Guard.Check(ctx, sess.ID, block.ToolName, input)
	if staysParked(ctx, sess) {
		err = tools.ErrParked
	}
	if errors.Is(err, tools.ErrParked) {
		return tools.Result{}, 0, err
	}
	if err != nil {
		return errorResult(fmt.Sprintf("guard error: %v", err)), 0, nil
	}

	approval := session.Approval{
		ToolUseID:    block.ToolUseID,
		Outcome:      dec.Reason,
		SavedPattern: dec.SavedPattern,
		SteerMessage: dec.SteerMessage,
	}
	resumesPark := sess.Parked != nil
	switch {
	case block.ToolName == "question":
		// Its result clears the park.
	case resumesPark && dec.Allow:
		if err := a.saveSynced(approval); err != nil {
			return tools.Result{}, 0, fmt.Errorf("%w (%w)", ErrApprovalNotSaved, err)
		}
	default:
		a.save(approval)
	}
	if dec.SaveError != nil {
		text := fmt.Sprintf("The rule was not saved, so this call is allowed only once. %v", dec.SaveError)
		a.notice(sess.ID, text)
		if sess.ParentID != "" {
			a.notice(sess.ParentID, fmt.Sprintf("Subagent %s: %s", sess.ID, text))
		}
	}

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
			return errorResult(dec.DenyInfo), 0, nil
		}
		if dec.SteerMessage != "" {
			a.mark.blocked = true
			return errorResult(steerDeniedPrefix + dec.SteerMessage), 0, nil
		}
		return skippedResult(common.SkipDenied, "Tool call denied by user."), 0, &DeniedError{Tool: block.ToolName, Summary: dec.Summary}
	}

	if dec.SudoPassword != "" {
		ctx = tools.WithSudoPassword(ctx, dec.SudoPassword)
	}

	a.mark.blocked = true
	res, elapsed, err := a.executeCall(sess, block, func() (tools.Result, error) { return tool.Execute(ctx, input) })
	if block.ToolName == "question" && res.IsError && staysParked(ctx, sess) {
		return res, elapsed, tools.ErrParked
	}
	if errors.Is(err, tools.ErrStopRun) {
		err = &DeniedError{Tool: block.ToolName, Summary: dec.Summary}
	}
	return res, elapsed, err
}

const steerDeniedPrefix = "The user denied this call, so it did not run. The user says:\n"

func (a *Agent) executeCall(sess *session.Session, block common.Block, execute func() (tools.Result, error)) (tools.Result, time.Duration, error) {
	a.emit(sess.ID, Event{
		Kind:       EventToolStarted,
		ToolCallID: block.ToolUseID,
		ToolName:   block.ToolName,
		InputJSON:  block.InputJSON,
		Dir:        shellDir(sess),
	})

	start := time.Now()
	res, err := safeExecute(block.ToolName, execute)
	elapsed := time.Since(start)
	if err != nil && !errors.Is(err, tools.ErrParked) {
		slog.Debug("tool execution error", "tool", block.ToolName, "err", err)
	}
	return res, elapsed, err
}

func errorResult(content string) tools.Result {
	return tools.Result{Content: content, IsError: true}
}

func skippedResult(kind common.SkipKind, content string) tools.Result {
	return tools.Result{Content: content, IsError: true, Skip: kind}
}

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
	result, err = execute()
	endsRun := errors.Is(err, tools.ErrStopRun) || errors.Is(err, tools.ErrParked)
	if err != nil && !endsRun && !result.IsError {
		result = errorResult(err.Error())
	}
	return result, err
}

func (a *Agent) recordToolResult(sess *session.Session, toolUseID string, res tools.Result, elapsed time.Duration) common.Block {
	a.save(session.ToolResult{
		ToolUseID: toolUseID,
		Content:   res.Content,
		IsError:   res.IsError,
		Dir:       shellDir(sess),
		Images:    res.Images,
		Skip:      res.Skip,
	})

	a.emit(sess.ID, Event{
		Kind:       EventToolResult,
		ToolCallID: toolUseID,
		Result: &ToolResult{
			ToolUseID: toolUseID,
			Content:   res.Content,
			IsError:   res.IsError,
			Duration:  elapsed,
			Skip:      res.Skip,
		},
	})

	return common.Block{
		Kind:       common.BlockToolResult,
		ToolUseID:  toolUseID,
		ResultText: res.Content,
		IsError:    res.IsError,
		Images:     res.Images,
		Skip:       res.Skip,
	}
}

func shellDir(sess *session.Session) string {
	if d := sess.Dir(); d != sess.CWD() {
		return d
	}
	return ""
}
