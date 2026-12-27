package openai

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"iter"
	"strconv"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type chunkDelta struct {
	Content          *string         `json:"content"`
	ReasoningContent *string         `json:"reasoning_content"`
	Reasoning        *string         `json:"reasoning"`
	ToolCalls        []chunkToolCall `json:"tool_calls"`
}

type chunkToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chunkChoice struct {
	Delta        chunkDelta `json:"delta"`
	FinishReason *string    `json:"finish_reason"`
}

type usagePayload struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type chunk struct {
	Object  string        `json:"object"`
	Choices []chunkChoice `json:"choices"`
	Usage   *usagePayload `json:"usage"`
	Error   *chunkError   `json:"error"`
}

type chunkError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    any    `json:"code"`
}

func (e *chunkError) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		return json.Unmarshal(data, &e.Message)
	}
	type fields chunkError
	return json.Unmarshal(data, (*fields)(e))
}

func (e *chunkError) status() int {
	switch c := e.Code.(type) {
	case float64:
		return int(c)
	case string:
		n, _ := strconv.Atoi(c)
		return n
	}
	return 0
}

func (e *chunkError) transient() bool {
	switch e.Type {
	case "server_error", "overloaded_error", "rate_limit_error":
		return true
	}
	return common.RetryableStatus(e.status()) || e.Code == "rate_limit_exceeded" || e.Code == "server_error"
}

func (e *chunkError) err() error {
	switch {
	case common.TimeoutStatus(e.status()):
		return common.ServerTimeout(e.asError())
	case e.transient():
		return common.Transient(e.asError())
	}
	return e.asError()
}

func (e *chunkError) asError() error {
	msg := e.Message
	if msg == "" {
		msg = "unknown error"
	}
	var detail string
	switch {
	case e.Type != "" && e.Code != nil:
		detail = fmt.Sprintf(" (%s/%v)", e.Type, e.Code)
	case e.Type != "":
		detail = fmt.Sprintf(" (%s)", e.Type)
	case e.Code != nil:
		detail = fmt.Sprintf(" (%v)", e.Code)
	}
	return fmt.Errorf("openai: stream error%s: %s", detail, msg)
}

func newToolCallID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "call_" + hex.EncodeToString(b)
}

type toolState struct {
	id      string
	name    string
	argsBuf []byte
}

func translateEvents(frames iter.Seq[common.SSEFrame]) iter.Seq[common.StreamEvent] {
	return func(yield func(common.StreamEvent) bool) {
		t := &translator{yield: yield, tools: map[int]*toolState{}}
		for frame := range frames {
			if !t.frame(frame) {
				return
			}
		}
		if t.stopReason == "" {
			t.fail(common.ErrStreamEndedEarly)
			return
		}
		t.turnDone()
	}
}

type translator struct {
	yield       func(common.StreamEvent) bool
	tools       map[int]*toolState
	toolOrder   []*toolState
	stopReason  string
	usage       *common.Usage
	inReasoning bool
	hasText     bool
}

func (t *translator) frame(f common.SSEFrame) bool {
	if f.Err != nil {
		return t.fail(f.Err)
	}
	if f.Data == "" {
		return true
	}
	if strings.TrimSpace(f.Data) == "[DONE]" {
		if missing := t.missingAtDone(); missing != "" {
			return t.fail(fmt.Errorf("openai: the reply ended with %s and no finish_reason", missing))
		}
		t.turnDone()
		return false
	}

	var c chunk
	if err := json.Unmarshal([]byte(f.Data), &c); err != nil {
		return t.fail(fmt.Errorf("openai: parse chunk: %w", err))
	}
	if c.Object == "error" && c.Error == nil {
		var top chunkError
		if err := json.Unmarshal([]byte(f.Data), &top); err != nil {
			return t.fail(fmt.Errorf("openai: parse chunk: %w", err))
		}
		return t.fail(top.asError())
	}
	if c.Error != nil {
		return t.fail(c.Error.err())
	}

	if c.Usage != nil {
		t.usage = &common.Usage{
			InputTokens:  c.Usage.PromptTokens,
			OutputTokens: c.Usage.CompletionTokens,
		}
	}
	for _, ch := range c.Choices {
		if !t.choice(ch) {
			return false
		}
	}

	if t.stopReason != "" && c.Usage != nil {
		t.turnDone()
		return false
	}
	return true
}

func (t *translator) missingAtDone() string {
	if t.stopReason != "" {
		return ""
	}
	for _, ts := range t.toolOrder {
		if len(ts.argsBuf) > 0 && !json.Valid(ts.argsBuf) {
			return "half a tool call"
		}
	}
	if !t.hasText && len(t.toolOrder) == 0 {
		return "no content"
	}
	return ""
}

func (t *translator) fail(err error) bool {
	t.yield(common.StreamEvent{Kind: common.EventError, Err: err})
	return false
}

func (t *translator) choice(ch chunkChoice) bool {
	if ch.FinishReason != nil && *ch.FinishReason != "" {
		t.stopReason = common.ServerStopReason(*ch.FinishReason)
	}
	delta := ch.Delta

	reasoning := delta.ReasoningContent
	if reasoning == nil || *reasoning == "" {
		reasoning = delta.Reasoning
	}
	if reasoning != nil && *reasoning != "" {
		t.inReasoning = true
		if !t.yield(common.StreamEvent{
			Kind:          common.EventThinkingDelta,
			ThinkingDelta: *reasoning,
		}) {
			return false
		}
	}

	if delta.Content != nil && *delta.Content != "" {
		if !t.finishReasoning() {
			return false
		}
		t.hasText = true
		if !t.yield(common.StreamEvent{
			Kind:      common.EventTextDelta,
			TextDelta: *delta.Content,
		}) {
			return false
		}
	}

	for _, tc := range delta.ToolCalls {
		t.toolCallDelta(tc)
	}
	return true
}

func (t *translator) toolCallDelta(tc chunkToolCall) {
	ts, exists := t.tools[tc.Index]
	if !exists || (tc.ID != "" && ts.id != "" && tc.ID != ts.id) {
		ts = &toolState{}
		t.tools[tc.Index] = ts
		t.toolOrder = append(t.toolOrder, ts)
	}
	if tc.ID != "" {
		ts.id = tc.ID
	}
	if tc.Function.Name != "" {
		ts.name = tc.Function.Name
	}
	ts.argsBuf = append(ts.argsBuf, []byte(tc.Function.Arguments)...)
}

func (t *translator) finishReasoning() bool {
	if !t.inReasoning {
		return true
	}
	t.inReasoning = false
	return t.yield(common.StreamEvent{Kind: common.EventThinkingDone})
}

func (t *translator) turnDone() {
	if !t.finishReasoning() {
		return
	}
	for _, ts := range t.toolOrder {
		if ts.id == "" {
			ts.id = newToolCallID()
		}
		if !t.yield(common.StreamEvent{
			Kind:       common.EventToolCallDone,
			ToolCallID: ts.id,
			ToolName:   ts.name,
			InputJSON:  string(ts.argsBuf),
		}) {
			return
		}
	}
	t.yield(common.StreamEvent{
		Kind:       common.EventTurnDone,
		StopReason: t.stopReason,
		Usage:      t.usage,
	})
}
