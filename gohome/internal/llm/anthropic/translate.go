package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// --- JSON shapes for SSE data payloads ---

type msgStartData struct {
	Type    string `json:"type"`
	Message struct {
		Usage msgStartUsage `json:"usage"`
	} `json:"message"`
}

type msgStartUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

type msgDeltaData struct {
	Type  string `json:"type"`
	Delta struct {
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Usage struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

type contentBlockStartData struct {
	Type         string `json:"type"`
	Index        int    `json:"index"`
	ContentBlock struct {
		Type string `json:"type"`
		// for tool_use
		ID   string `json:"id"`
		Name string `json:"name"`
		// for redacted_thinking
		Data string `json:"data"`
	} `json:"content_block"`
}

type contentBlockDeltaData struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`         // for text_delta
		PartialJSON string `json:"partial_json"` // for input_json_delta
		Thinking    string `json:"thinking"`     // for thinking_delta
		Signature   string `json:"signature"`    // for signature_delta
	} `json:"delta"`
}

// toolBlock accumulates state for an open tool_use content block.
type toolBlock struct {
	id       string
	name     string
	inputBuf []byte
}

// translateEvents reads SSE frames and converts them to common.StreamEvent.
// It maintains a state machine tracking open content blocks by index. Frames
// are read in the goroutine that sends the events. When ctx is cancelled, the
// goroutine exits at its next send or frame.
func translateEvents(ctx context.Context, frames iter.Seq[common.SSEFrame]) <-chan common.StreamEvent {
	ch := make(chan common.StreamEvent, 16)

	go func() {
		defer close(ch)

		// blockTypes tracks the content block type at each index ("text",
		// "tool_use", "thinking", "redacted_thinking")
		blockTypes := map[int]string{}
		// toolBlocks accumulates tool_use state per block index
		toolBlocks := map[int]*toolBlock{}
		// sigBufs accumulates signature deltas per thinking block index
		sigBufs := map[int][]byte{}

		var usage common.Usage
		var stopReason string
		gotStop := false // set once message_stop has been received

		send := func(e common.StreamEvent) bool {
			select {
			case ch <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}

		for frame := range frames {
			if ctx.Err() != nil {
				return
			}
			// A read error keeps its type, so callers can match causes
			// such as common.ErrStreamIdle.
			if frame.Err != nil {
				send(common.StreamEvent{Kind: common.EventError, Err: frame.Err})
				return
			}

			switch frame.Event {
			case "error":
				send(common.StreamEvent{Kind: common.EventError, Err: streamError(frame.Data)})
				return

			case "message_start":
				var d msgStartData
				if err := json.Unmarshal([]byte(frame.Data), &d); err != nil {
					send(common.StreamEvent{Kind: common.EventError, Err: err})
					return
				}
				usage.InputTokens = d.Message.Usage.InputTokens
				usage.CacheReadTokens = d.Message.Usage.CacheReadInputTokens
				usage.CacheWriteTokens = d.Message.Usage.CacheCreationInputTokens

			case "content_block_start":
				var d contentBlockStartData
				if err := json.Unmarshal([]byte(frame.Data), &d); err != nil {
					send(common.StreamEvent{Kind: common.EventError, Err: err})
					return
				}
				blockTypes[d.Index] = d.ContentBlock.Type
				switch d.ContentBlock.Type {
				case "tool_use":
					toolBlocks[d.Index] = &toolBlock{
						id:   d.ContentBlock.ID,
						name: d.ContentBlock.Name,
					}
				case "redacted_thinking":
					// The whole block arrives here; it has no deltas.
					if !send(common.StreamEvent{
						Kind: common.EventRedactedThinking,
						Data: d.ContentBlock.Data,
					}) {
						return
					}
				}

			case "content_block_delta":
				var d contentBlockDeltaData
				if err := json.Unmarshal([]byte(frame.Data), &d); err != nil {
					send(common.StreamEvent{Kind: common.EventError, Err: err})
					return
				}
				switch d.Delta.Type {
				case "text_delta":
					if !send(common.StreamEvent{
						Kind:      common.EventTextDelta,
						TextDelta: d.Delta.Text,
					}) {
						return
					}
				case "thinking_delta":
					if !send(common.StreamEvent{
						Kind:          common.EventThinkingDelta,
						ThinkingDelta: d.Delta.Thinking,
					}) {
						return
					}
				case "signature_delta":
					sigBufs[d.Index] = append(sigBufs[d.Index], []byte(d.Delta.Signature)...)
				case "input_json_delta":
					if tb, ok := toolBlocks[d.Index]; ok {
						tb.inputBuf = append(tb.inputBuf, []byte(d.Delta.PartialJSON)...)
					}
				}

			case "content_block_stop":
				// parse the index to finalize tool blocks
				var raw struct {
					Index int `json:"index"`
				}
				if err := json.Unmarshal([]byte(frame.Data), &raw); err != nil {
					send(common.StreamEvent{Kind: common.EventError, Err: err})
					return
				}
				switch blockTypes[raw.Index] {
				case "thinking":
					if !send(common.StreamEvent{
						Kind:      common.EventThinkingDone,
						Signature: string(sigBufs[raw.Index]),
					}) {
						return
					}
					delete(sigBufs, raw.Index)
				case "tool_use":
					tb := toolBlocks[raw.Index]
					if tb != nil {
						if !send(common.StreamEvent{
							Kind:       common.EventToolCallDone,
							ToolCallID: tb.id,
							ToolName:   tb.name,
							InputJSON:  string(tb.inputBuf),
						}) {
							return
						}
					}
					delete(toolBlocks, raw.Index)
				}
				delete(blockTypes, raw.Index)

			case "message_delta":
				var d msgDeltaData
				if err := json.Unmarshal([]byte(frame.Data), &d); err != nil {
					send(common.StreamEvent{Kind: common.EventError, Err: err})
					return
				}
				stopReason = d.Delta.StopReason
				usage.OutputTokens = d.Usage.OutputTokens
				// Some endpoints send zero input counts in message_start and the
				// real counts here. Override (never add) when non-zero, because
				// the real API may repeat the same cumulative counts.
				if d.Usage.InputTokens != 0 {
					usage.InputTokens = d.Usage.InputTokens
				}
				if d.Usage.CacheReadInputTokens != 0 {
					usage.CacheReadTokens = d.Usage.CacheReadInputTokens
				}
				if d.Usage.CacheCreationInputTokens != 0 {
					usage.CacheWriteTokens = d.Usage.CacheCreationInputTokens
				}

			case "message_stop":
				gotStop = true
				u := usage // copy
				send(common.StreamEvent{
					Kind:       common.EventTurnDone,
					StopReason: stopReason,
					Usage:      &u,
				})

			// Unknown event types (e.g. "ping") are silently ignored.
			default:
			}
		}

		// EOF before message_stop means the stream was cut off (unless it
		// was cancelled).
		if !gotStop && ctx.Err() == nil {
			send(common.StreamEvent{Kind: common.EventError, Err: common.ErrStreamEndedEarly})
		}
	}()

	return ch
}

// streamError builds the error for an SSE "error" frame. An overloaded_error
// wraps common.ErrOverloaded; an api_error or rate_limit_error is marked
// common.Transient. Callers can retry both before any content arrives.
func streamError(data string) error {
	var d struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(data), &d)
	switch d.Error.Type {
	case "overloaded_error":
		return fmt.Errorf("%w: %s", common.ErrOverloaded, data)
	case "api_error", "rate_limit_error":
		return common.Transient(fmt.Errorf("%s", data))
	}
	return fmt.Errorf("%s", data)
}
