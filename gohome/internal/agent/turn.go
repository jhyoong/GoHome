package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// imagesRejectedNotice is shown once when the server rejects a request with
// images and later requests send text instead.
const imagesRejectedNotice = "The server rejected the request with images. Images in this session are now sent as text. Switch to a vision model to send images."

// emitTurnError reports a turn failure to the frontend so the user sees it.
func (a *Agent) emitTurnError(sessionID string, err error) {
	a.emit(sessionID, Event{
		Kind:       EventError,
		Err:        err,
		ErrMessage: err.Error(),
	})
}

// Turn executes one LLM request/response cycle, consuming all streaming
// events until the turn ends (EventTurnDone) or an error occurs.
//
// It mutates sess.History by appending the assistant message, persists an
// AssistantMessage to a.State.Writer() (if non-nil), and forwards events to
// a.Frontend.
//
// Returns the usage of the turn, or an error if the stream failed. A
// cancelled context causes the event loop to stop early: the text streamed
// so far is recorded or the run is removed (endCancelled), and Run is
// responsible for wrapping the cancel into the appropriate events/errors.
func (a *Agent) Turn(ctx context.Context, sess *session.Session) (*common.Usage, error) {
	client, ms := a.State.ClientAndModel()
	system := a.Prompt.Text()
	// After the server rejected images, send text placeholders instead.
	imagesOff := a.State.ImagesOff()
	msgs := joinUserMessages(sess.History)
	if imagesOff {
		msgs = common.WithoutImages(msgs)
	}
	req := common.Request{
		Model:           ms.Name,
		System:          system,
		Messages:        msgs,
		Tools:           a.Tools.Schemas(),
		MaxTokens:       ms.requestMaxTokens(),
		Thinking:        ms.Thinking,
		ThinkingBudget:  ms.ThinkingBudget,
		ReasoningEffort: ms.ReasoningEffort,
		OnRetry:         a.retryNotice(sess.ID),
	}

	start := time.Now()
	if client == nil {
		err := ErrNoClient
		a.emitTurnError(sess.ID, err)
		return nil, err
	}
	var (
		// blocks holds content blocks in arrival order. Text and thinking
		// deltas extend the last block while it is still open.
		blocks []common.Block
		open   bool // last block is a text or thinking block still receiving deltas
		// openText collects the text of the open block. closeOpen copies it
		// into the block, so each delta costs O(len(delta)).
		openText   strings.Builder
		stopReason string
		usage      *common.Usage
	)
	// closeOpen stores the collected text in the open block and closes it.
	closeOpen := func() {
		if open {
			blocks[len(blocks)-1].Text = openText.String()
		}
		openText.Reset()
		open = false
	}
	// appendDelta adds text to the open block of the given kind, or starts a
	// new block if the last block is closed or of another kind.
	// Empty deltas are ignored so no empty block is created.
	appendDelta := func(kind common.BlockKind, text string) {
		if text == "" {
			return
		}
		if open && blocks[len(blocks)-1].Kind == kind {
			openText.WriteString(text)
			return
		}
		closeOpen()
		blocks = append(blocks, common.Block{Kind: kind})
		openText.WriteString(text)
		open = true
	}

	// The client retries failures that come before the first event
	// (common.StreamRequest), so Turn only adds the image fallback.
	events, err := client.Stream(ctx, req)
	// The server refused a request with images: send it once more with text
	// in place of the images. When it takes that, keep doing so for this
	// model; otherwise the images were not the reason. Only a 4xx answer
	// counts; a timeout, 5xx or connection error may mean the server is still
	// working on it (ADR-010).
	if err != nil && ctx.Err() == nil && !imagesOff && common.MayRejectImages(err) && common.HasImages(req.Messages) {
		slog.Debug("agent: request with images rejected, sending text instead", "err", err)
		req.Messages = common.WithoutImages(joinUserMessages(sess.History))
		events, err = client.Stream(ctx, req)
		if err == nil && a.State.TurnImagesOff(ms) {
			a.notice(sess.ID, imagesRejectedNotice)
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			a.emitTurnError(sess.ID, err)
		}
		return nil, err
	}

	// cancelled records the text streamed so far with the cancel marker,
	// so the reply the user saw is kept (follow-up 69), or removes the whole
	// run (ADR-029). Partial thinking and tool calls are dropped. Run handles
	// the rest of the cancel.
	cancelled := func() (*common.Usage, error) {
		closeOpen()
		var partial strings.Builder
		for _, b := range blocks {
			if b.Kind == common.BlockText {
				partial.WriteString(b.Text)
			}
		}
		a.endCancelled(ctx, sess, partial.String())
		return nil, ctx.Err()
	}

	for {
		select {
		case <-ctx.Done():
			return cancelled()

		case ev, ok := <-events:
			if !ok {
				// Channel closed without EventTurnDone: the stream was cut off.
				if ctx.Err() != nil {
					return cancelled()
				}
				err := common.ErrStreamEndedEarly
				a.emitTurnError(sess.ID, err)
				return nil, err
			}

			switch ev.Kind {
			case common.EventTextDelta:
				appendDelta(common.BlockText, ev.TextDelta)
				a.emit(sess.ID, Event{
					Kind:      EventTokenDelta,
					TextDelta: ev.TextDelta,
				})

			case common.EventThinkingDelta:
				appendDelta(common.BlockThinking, ev.ThinkingDelta)
				a.emit(sess.ID, Event{
					Kind:          EventThinkingDelta,
					ThinkingDelta: ev.ThinkingDelta,
				})

			case common.EventThinkingDone:
				// Each thinking block keeps its own signature. A block with no
				// deltas but a signature (display "omitted") is kept; an empty
				// block with no signature (OpenAI) is skipped.
				if open && blocks[len(blocks)-1].Kind == common.BlockThinking {
					blocks[len(blocks)-1].Signature = ev.Signature
				} else if ev.Signature != "" {
					closeOpen() // an open text block must not take the new block's place
					blocks = append(blocks, common.Block{Kind: common.BlockThinking, Signature: ev.Signature})
				}
				closeOpen()
				a.emit(sess.ID, Event{
					Kind: EventThinkingDone,
				})

			case common.EventRedactedThinking:
				closeOpen()
				blocks = append(blocks, common.Block{Kind: common.BlockRedactedThinking, Data: ev.Data})

			case common.EventToolCallDone:
				// Invalid input (e.g. cut off by max_tokens) is stored as {}
				// and marked so Run returns an error result instead of running it.
				input := ev.InputJSON
				invalid := input != "" && !json.Valid([]byte(input))
				if invalid {
					input = "{}"
				}
				closeOpen()
				blocks = append(blocks, common.Block{
					Kind:         common.BlockToolUse,
					ToolUseID:    ev.ToolCallID,
					ToolName:     ev.ToolName,
					InputJSON:    input,
					InvalidInput: invalid,
				})
				a.emit(sess.ID, Event{
					Kind:       EventToolCallDone,
					ToolCallID: ev.ToolCallID,
					ToolName:   ev.ToolName,
					InputJSON:  input,
				})

			case common.EventTurnDone:
				stopReason = ev.StopReason
				usage = ev.Usage
				goto done

			case common.EventError:
				a.emitTurnError(sess.ID, ev.Err)
				return nil, ev.Err

			default:
				// Log unknown event kinds so they are visible rather than
				// silently dropped.
				slog.Debug("agent: unhandled stream event", "kind", ev.Kind)
			}
		}
	}

done:
	closeOpen()
	elapsed := time.Since(start)

	// Only persist and append when the assistant message has content.
	// Skipping an empty message prevents a malformed zero-content assistant
	// message from reaching wire adapters (which require at least one block).
	if len(blocks) > 0 {
		assistantMsg := common.Message{
			Role:       common.RoleAssistant,
			Content:    blocks,
			StopReason: stopReason,
		}
		sess.History = append(sess.History, assistantMsg)

		a.save(session.AssistantMessage{
			Content:    blocks,
			StopReason: stopReason,
			Usage:      usage,
		})
	}

	// Build turn stats from usage and elapsed time. EventTurnDone is sent
	// even when the assistant message was empty, so the frontend always
	// sees the turn end.
	var stats *TurnStats
	if usage != nil {
		stats = &TurnStats{
			OutputTokens:     usage.OutputTokens,
			InputTokens:      usage.InputTokens,
			CacheReadTokens:  usage.CacheReadTokens,
			CacheWriteTokens: usage.CacheWriteTokens,
			Elapsed:          elapsed,
		}
		a.emit(sess.ID, Event{
			Kind:  EventUsageUpdated,
			Usage: usage,
		})
	}
	if notice := common.TokenLimitNotice(stopReason); notice != "" {
		a.notice(sess.ID, notice)
	}
	a.emit(sess.ID, Event{
		Kind:       EventTurnDone,
		StopReason: stopReason,
		TurnStats:  stats,
	})

	return usage, nil
}
