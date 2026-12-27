package anthropic

import (
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type msgStartData struct {
	Message struct {
		Usage usageData `json:"usage"`
	} `json:"message"`
}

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
		ID   string `json:"id"`
		Name string `json:"name"`
		Data string `json:"data"`
	} `json:"content_block"`
}

type contentBlockDeltaData struct {
	Index int `json:"index"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
	} `json:"delta"`
}

type blockStopData struct {
	Index int `json:"index"`
}

type toolBlock struct {
	id       string
	name     string
	inputBuf []byte
}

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
		t.fail(common.ErrStreamEndedEarly)
	}
}

type translator struct {
	yield      func(common.StreamEvent) bool
	blockTypes map[int]string
	toolBlocks map[int]*toolBlock
	sigBufs    map[int][]byte
	usage      common.Usage
	stopReason string
}

func (t *translator) frame(f common.SSEFrame) bool {
	if f.Err != nil {
		return t.fail(f.Err)
	}
	event := f.Event
	if event == "" {
		var d struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(f.Data), &d)
		event = d.Type
	}
	switch event {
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

func decode[T any](t *translator, data string, handle func(T) bool) bool {
	var d T
	if err := json.Unmarshal([]byte(data), &d); err != nil {
		return t.fail(err)
	}
	return handle(d)
}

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
	if d.Delta.StopReason != "" {
		t.stopReason = common.ServerStopReason(d.Delta.StopReason)
	}
	if d.Usage.OutputTokens != 0 {
		t.usage.OutputTokens = d.Usage.OutputTokens
	}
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

func (t *translator) messageStop() bool {
	if !t.finishOpenToolCalls() {
		return false
	}
	u := t.usage
	t.yield(common.StreamEvent{
		Kind:       common.EventTurnDone,
		StopReason: t.stopReason,
		Usage:      &u,
	})
	return false
}

func (t *translator) finishOpenToolCalls() bool {
	_, cutOff := common.CutOff(t.stopReason)
	open := slices.Sorted(maps.Keys(t.toolBlocks))
	for _, i := range open {
		if !cutOff && !json.Valid(t.toolBlocks[i].inputBuf) {
			return t.fail(errors.New("anthropic: the reply ended with half a tool call"))
		}
	}
	for _, i := range open {
		if !t.blockStop(blockStopData{Index: i}) {
			return false
		}
	}
	return true
}

// LiteLLM sends timeouts as plain api_error.
const liteLLMTimeout = "litellm.Timeout"

func streamError(data string) error {
	var d struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(data), &d)
	if d.Error.Type == "timeout_error" || strings.HasPrefix(d.Error.Message, liteLLMTimeout) {
		return common.ServerTimeout(errors.New(data))
	}
	switch d.Error.Type {
	case "overloaded_error":
		return fmt.Errorf("%w: %s", common.ErrOverloaded, data)
	case "api_error", "rate_limit_error":
		return common.Transient(fmt.Errorf("%s", data))
	}
	return fmt.Errorf("%s", data)
}
