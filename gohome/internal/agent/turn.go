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

const imagesRejectedNotice = "The server rejected the request with images. Images in this session are now sent as text. Switch to a vision model to send images."

const (
	emptyReplyText   = common.EmptyReplyText
	emptyReplyNotice = "The model sent an empty reply."
)

func (a *Agent) emitTurnError(sessionID string, err error) {
	a.emit(sessionID, Event{
		Kind:       EventError,
		Err:        err,
		ErrMessage: err.Error(),
	})
}

func (a *Agent) Turn(ctx context.Context, sess *session.Session) (*common.Usage, error) {
	client, ms := a.State.ClientAndModel()
	system := a.Prompt.Text()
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
		blocks     []common.Block
		open       bool
		openText   strings.Builder
		stopReason string
		usage      *common.Usage
	)
	closeOpen := func() {
		if open {
			blocks[len(blocks)-1].Text = openText.String()
		}
		openText.Reset()
		open = false
	}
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

	events, err := client.Stream(ctx, req)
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
				if open && blocks[len(blocks)-1].Kind == common.BlockThinking {
					blocks[len(blocks)-1].Signature = ev.Signature
				} else if ev.Signature != "" {
					closeOpen()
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
				slog.Debug("agent: unhandled stream event", "kind", ev.Kind)
			}
		}
	}

done:
	closeOpen()
	elapsed := time.Since(start)

	a.lastReply = replyText(blocks)
	if len(blocks) == 0 {
		blocks = []common.Block{{Kind: common.BlockText, Text: emptyReplyText}}
	}
	sess.History = append(sess.History, common.Message{
		Role:       common.RoleAssistant,
		Content:    blocks,
		StopReason: stopReason,
	})
	a.save(session.AssistantMessage{
		Content:    blocks,
		StopReason: stopReason,
		Usage:      usage,
	})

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
	notice := common.StopNotice(stopReason)
	if notice == "" && a.lastReply == "" && len(toolCalls(sess.History)) == 0 {
		notice = emptyReplyNotice
	}
	if notice != "" {
		a.notice(sess.ID, notice)
	}
	a.emit(sess.ID, Event{
		Kind:       EventTurnDone,
		StopReason: stopReason,
		TurnStats:  stats,
	})

	return usage, nil
}
