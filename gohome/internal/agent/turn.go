package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

const imagesRejectedNotice = "The server rejected the request with images. Images in this session are now sent as text. Switch to a vision model to send images."

const emptyReplyNotice = "The model sent an empty reply."

func (a *Agent) emitTurnError(sessionID string, err error) {
	a.emit(sessionID, Event{
		Kind:       EventError,
		Err:        err,
		ErrMessage: err.Error(),
	})
}

type replyBuilder struct {
	blocks []common.Block
	open   bool
	text   strings.Builder
}

func (r *replyBuilder) closeOpen() {
	if r.open {
		r.blocks[len(r.blocks)-1].Text = r.text.String()
	}
	r.text.Reset()
	r.open = false
}

func (r *replyBuilder) add(b common.Block) {
	r.closeOpen()
	r.blocks = append(r.blocks, b)
}

func (r *replyBuilder) delta(kind common.BlockKind, text string) {
	if text == "" {
		return
	}
	if !r.open || r.blocks[len(r.blocks)-1].Kind != kind {
		r.add(common.Block{Kind: kind})
		r.open = true
	}
	r.text.WriteString(text)
}

func (r *replyBuilder) thinkingDone(signature string) {
	if r.open && r.blocks[len(r.blocks)-1].Kind == common.BlockThinking {
		r.blocks[len(r.blocks)-1].Signature = signature
	} else if signature != "" {
		r.add(common.Block{Kind: common.BlockThinking, Signature: signature})
	}
	r.closeOpen()
}

func (a *Agent) Turn(ctx context.Context, sess *session.Session) (*common.Usage, error) {
	start := time.Now()
	events, err := a.openStream(ctx, sess)
	if err != nil {
		if ctx.Err() == nil {
			a.emitTurnError(sess.ID, err)
		}
		return nil, err
	}

	var reply replyBuilder
	end, err := a.readReply(ctx, sess, events, &reply)
	reply.closeOpen()
	if ctx.Err() != nil && err != nil {
		a.endCancelled(ctx, sess, joinText(reply.blocks))
		return nil, ctx.Err()
	}
	if err != nil {
		a.emitTurnError(sess.ID, err)
		return nil, err
	}
	a.finishReply(sess, reply.blocks, end, time.Since(start))
	return end.Usage, nil
}

func (a *Agent) openStream(ctx context.Context, sess *session.Session) (<-chan common.StreamEvent, error) {
	client, ms := a.State.ClientAndModel()
	if client == nil {
		return nil, ErrNoClient
	}
	imagesOff := a.State.ImagesOff()
	msgs := joinUserMessages(sess.History)
	if imagesOff {
		msgs = common.WithoutImages(msgs)
	}
	req := common.Request{
		Model:           ms.Name,
		System:          a.Prompt.Text(),
		Messages:        msgs,
		Tools:           a.Tools.Schemas(),
		MaxTokens:       ms.requestMaxTokens(),
		Thinking:        ms.Thinking,
		ThinkingBudget:  ms.ThinkingBudget,
		ReasoningEffort: ms.ReasoningEffort,
		OnRetry:         a.retryNotice(sess.ID, false),
	}
	events, err := client.Stream(ctx, req)
	if err != nil && ctx.Err() == nil && !imagesOff && common.MayRejectImages(err) && common.HasImages(req.Messages) {
		slog.Debug("agent: request with images rejected, sending text instead", "err", err)
		req.Messages = common.WithoutImages(req.Messages)
		events, err = client.Stream(ctx, req)
		if err == nil && a.State.TurnImagesOff(ms) {
			a.notice(sess.ID, imagesRejectedNotice)
		}
	}
	return events, err
}

func (a *Agent) readReply(ctx context.Context, sess *session.Session, events <-chan common.StreamEvent, reply *replyBuilder) (end common.StreamEvent, err error) {
	for {
		select {
		case <-ctx.Done():
			return end, ctx.Err()

		case ev, ok := <-events:
			if !ok {
				return end, cmp.Or(ctx.Err(), common.ErrStreamEndedEarly)
			}

			switch ev.Kind {
			case common.EventTextDelta:
				reply.delta(common.BlockText, ev.TextDelta)
				a.emit(sess.ID, Event{
					Kind:      EventTokenDelta,
					TextDelta: ev.TextDelta,
				})

			case common.EventThinkingDelta:
				reply.delta(common.BlockThinking, ev.ThinkingDelta)
				a.emit(sess.ID, Event{
					Kind:          EventThinkingDelta,
					ThinkingDelta: ev.ThinkingDelta,
				})

			case common.EventThinkingDone:
				reply.thinkingDone(ev.Signature)
				a.emit(sess.ID, Event{
					Kind: EventThinkingDone,
				})

			case common.EventRedactedThinking:
				reply.add(common.Block{Kind: common.BlockRedactedThinking, Data: ev.Data})

			case common.EventToolCallDone:
				input := ev.InputJSON
				invalid := input != "" && !json.Valid([]byte(input))
				if invalid {
					input = "{}"
				}
				reply.add(common.Block{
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
					Dir:        shellDir(sess),
				})

			case common.EventTurnDone:
				return ev, nil

			case common.EventError:
				return end, ev.Err

			default:
				slog.Debug("agent: unhandled stream event", "kind", ev.Kind)
			}
		}
	}
}

func (a *Agent) finishReply(sess *session.Session, blocks []common.Block, end common.StreamEvent, elapsed time.Duration) {
	stopReason, usage := end.StopReason, end.Usage

	a.lastReply = replyText(blocks)
	if len(blocks) == 0 {
		blocks = []common.Block{{Kind: common.BlockText, Text: common.EmptyReplyText}}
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
}
