package anthropic

import (
	"encoding/json"
	"fmt"
	"iter"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// --- JSON shapes for SSE data payloads ---

type msgStartData struct {
	Message struct {
		Usage usageData `json:"usage"`
	} `json:"message"`
}

// usageData is the usage object in message_start and message_delta. The
// message_start parser does not read OutputTokens.
type usageData struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

type msgDeltaData struct {
	Delta struct {
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Usage usageData `json:"usage"`
}

type contentBlockStartData struct {
	Index        int `json:"index"`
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
	Index int `json:"index"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`         // for text_delta
		PartialJSON string `json:"partial_json"` // for input_json_delta
		Thinking    string `json:"thinking"`     // for thinking_delta
		Signature   string `json:"signature"`    // for signature_delta
	} `json:"delta"`
}

// blockStopData is the content_block_stop payload.
type blockStopData struct {
	Index int `json:"index"`
}

// toolBlock accumulates state for an open tool_use content block.
type toolBlock struct {
	id       string
	name     string
	inputBuf []byte
}

// translateEvents returns the common.StreamEvent values of SSE frames. A
// frame is read only when the next event is asked for, and reading stops at
// message_stop or when the caller stops ranging.
func translateEvents(frames iter.Seq[common.SSEFrame]) iter.Seq[common.StreamEvent] {
	return func(yield func(common.StreamEvent) bool) {
		t := &translator{
			yield:      yield,
			blockTypes: map[int]string{},
			toolBlocks: map[int]*toolBlock{},
			sigBufs:    map[int][]byte{},
		}
		for frame := range frames {
			if !t.frame(frame) {
				return
			}
		}
		// EOF before message_stop means the stream was cut off. After a
		// cancel, the caller does not pass this on.
		t.fail(common.ErrStreamEndedEarly)
	}
}

// translator is the state of one translateEvents run: a state machine
// tracking open content blocks by index. Each frame method reports whether
// to read the next frame; it returns false after the last event, after an
// error, and when yield returns false.
type translator struct {
	yield func(common.StreamEvent) bool
	// blockTypes tracks the content block type at each index ("text",
	// "tool_use", "thinking", "redacted_thinking").
	blockTypes map[int]string
	// toolBlocks accumulates tool_use state per block index.
	toolBlocks map[int]*toolBlock
	// sigBufs accumulates signature deltas per thinking block index.
	sigBufs    map[int][]byte
	usage      common.Usage
	stopReason string
}

// frame handles one SSE frame. Unknown event types (e.g. "ping") are
// ignored.
func (t *translator) frame(f common.SSEFrame) bool {
	// A read error keeps its type, so callers can match causes such as
	// common.ErrStreamIdle.
	if f.Err != nil {
		return t.fail(f.Err)
	}
	switch f.Event {
	case "error":
		return t.fail(streamError(f.Data))
	case "message_start":
		return decode(t, f.Data, t.messageStart)
	case "content_block_start":
		return decode(t, f.Data, t.blockStart)
	case "content_block_delta":
		return decode(t, f.Data, t.blockDelta)
	case "content_block_stop":
		return decode(t, f.Data, t.blockStop)
	case "message_delta":
		return decode(t, f.Data, t.messageDelta)
	case "message_stop":
		return t.messageStop()
	}
	return true
}

// decode parses data into a T and passes it to handle. A parse error ends
// the stream with an EventError.
func decode[T any](t *translator, data string, handle func(T) bool) bool {
	var d T
	if err := json.Unmarshal([]byte(data), &d); err != nil {
		return t.fail(err)
	}
	return handle(d)
}

// fail sends err as an EventError and ends the stream.
func (t *translator) fail(err error) bool {
	t.yield(common.StreamEvent{Kind: common.EventError, Err: err})
	return false
}

func (t *translator) messageStart(d msgStartData) bool {
	t.usage.InputTokens = d.Message.Usage.InputTokens
	t.usage.CacheReadTokens = d.Message.Usage.CacheReadInputTokens
	t.usage.CacheWriteTokens = d.Message.Usage.CacheCreationInputTokens
	return true
}

func (t *translator) blockStart(d contentBlockStartData) bool {
	t.blockTypes[d.Index] = d.ContentBlock.Type
	switch d.ContentBlock.Type {
	case "tool_use":
		t.toolBlocks[d.Index] = &toolBlock{
			id:   d.ContentBlock.ID,
			name: d.ContentBlock.Name,
		}
	case "redacted_thinking":
		// The whole block arrives here; it has no deltas.
		return t.yield(common.StreamEvent{
			Kind: common.EventRedactedThinking,
			Data: d.ContentBlock.Data,
		})
	}
	return true
}

func (t *translator) blockDelta(d contentBlockDeltaData) bool {
	switch d.Delta.Type {
	case "text_delta":
		return t.yield(common.StreamEvent{
			Kind:      common.EventTextDelta,
			TextDelta: d.Delta.Text,
		})
	case "thinking_delta":
		return t.yield(common.StreamEvent{
			Kind:          common.EventThinkingDelta,
			ThinkingDelta: d.Delta.Thinking,
		})
	case "signature_delta":
		t.sigBufs[d.Index] = append(t.sigBufs[d.Index], []byte(d.Delta.Signature)...)
	case "input_json_delta":
		if tb, ok := t.toolBlocks[d.Index]; ok {
			tb.inputBuf = append(tb.inputBuf, []byte(d.Delta.PartialJSON)...)
		}
	}
	return true
}

// blockStop finishes the block at d.Index: a thinking block sends its
// signature, a tool_use block sends the whole call.
func (t *translator) blockStop(d blockStopData) bool {
	ok := true
	switch t.blockTypes[d.Index] {
	case "thinking":
		ok = t.yield(common.StreamEvent{
			Kind:      common.EventThinkingDone,
			Signature: string(t.sigBufs[d.Index]),
		})
		delete(t.sigBufs, d.Index)
	case "tool_use":
		if tb := t.toolBlocks[d.Index]; tb != nil {
			ok = t.yield(common.StreamEvent{
				Kind:       common.EventToolCallDone,
				ToolCallID: tb.id,
				ToolName:   tb.name,
				InputJSON:  string(tb.inputBuf),
			})
		}
		delete(t.toolBlocks, d.Index)
	}
	delete(t.blockTypes, d.Index)
	return ok
}

func (t *translator) messageDelta(d msgDeltaData) bool {
	t.stopReason = d.Delta.StopReason
	t.usage.OutputTokens = d.Usage.OutputTokens
	// Some endpoints send zero input counts in message_start and the real
	// counts here. Override (never add) when non-zero, because the real API
	// may repeat the same cumulative counts.
	if d.Usage.InputTokens != 0 {
		t.usage.InputTokens = d.Usage.InputTokens
	}
	if d.Usage.CacheReadInputTokens != 0 {
		t.usage.CacheReadTokens = d.Usage.CacheReadInputTokens
	}
	if d.Usage.CacheCreationInputTokens != 0 {
		t.usage.CacheWriteTokens = d.Usage.CacheCreationInputTokens
	}
	return true
}

// messageStop ends the stream: the response is complete. Reading stops, so
// a body that stays open (for example behind a proxy) does not keep the
// stream open.
func (t *translator) messageStop() bool {
	u := t.usage // copy
	t.yield(common.StreamEvent{
		Kind:       common.EventTurnDone,
		StopReason: t.stopReason,
		Usage:      &u,
	})
	return false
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
