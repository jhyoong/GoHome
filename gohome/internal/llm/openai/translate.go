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

// --- JSON shapes for OpenAI stream chunk payloads ---

// chunkDelta is the delta object inside a choice.
type chunkDelta struct {
	Content          *string         `json:"content"`
	ReasoningContent *string         `json:"reasoning_content"`
	Reasoning        *string         `json:"reasoning"`
	ToolCalls        []chunkToolCall `json:"tool_calls"`
}

// chunkToolCall is a single tool_call delta element.
type chunkToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// chunkChoice is one element of the choices array.
type chunkChoice struct {
	Delta        chunkDelta `json:"delta"`
	FinishReason *string    `json:"finish_reason"`
}

// usagePayload is the usage object in the final usage chunk.
type usagePayload struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// chunk is the top-level OpenAI stream chunk.
type chunk struct {
	Choices []chunkChoice `json:"choices"`
	Usage   *usagePayload `json:"usage"`
	Error   *chunkError   `json:"error"`
}

// chunkError is an in-stream error object sent by some servers.
type chunkError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    any    `json:"code"`
}

// transient reports whether the error is worth retrying: a server, overload
// or rate limit error, or a code that is a retryable HTTP status.
func (e *chunkError) transient() bool {
	switch e.Type {
	case "server_error", "overloaded_error", "rate_limit_error":
		return true
	}
	switch c := e.Code.(type) {
	case float64:
		return common.RetryableStatus(int(c))
	case string:
		if n, err := strconv.Atoi(c); err == nil {
			return common.RetryableStatus(n)
		}
		return c == "rate_limit_exceeded" || c == "server_error"
	}
	return false
}

// err builds the error for an in-stream error chunk. A transient error is
// marked common.Transient, so it can be retried before any content arrives.
func (e *chunkError) err() error {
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
	err := fmt.Errorf("openai: stream error%s: %s", detail, msg)
	if e.transient() {
		err = common.Transient(err)
	}
	return err
}

// newToolCallID returns a unique id for a tool call the server sent without
// one: "call_" and 24 random hex digits.
func newToolCallID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b) // never fails; see crypto/rand.Read
	return "call_" + hex.EncodeToString(b)
}

// toolState accumulates state for an in-progress tool call keyed by index.
type toolState struct {
	id      string
	name    string
	argsBuf []byte
}

// translateEvents returns the common.StreamEvent values of OpenAI SSE
// frames. A frame is read only when the next event is asked for. Frames with
// no data are skipped, and the [DONE] sentinel ends the stream.
//
// Text delta handling:
//
//	Non-empty delta.content emits EventTextDelta.
//
// Tool call accumulation:
//
//	delta.tool_calls elements are keyed by index; arguments strings are
//	concatenated. A different non-empty id at a used index starts a new call.
//	When the turn ends ([DONE], the stream ending after a finish_reason, or
//	the early end below), one EventToolCallDone is emitted per accumulated
//	tool call, in start order.
//	A call that never got an id is given one (newToolCallID).
//
// Usage + turn done:
//
//	finish_reason from a choice sets the stop reason. A usage chunk
//	(choices empty, usage non-nil) captures token counts. On [DONE],
//	EventTurnDone is emitted with StopReason and non-nil Usage only when
//	a usage chunk was received. Once a finish_reason and a usage count
//	in that chunk or a later one are in, the turn ends without waiting
//	for [DONE], so a body that stays open does not hang the stream.
func translateEvents(frames iter.Seq[common.SSEFrame]) iter.Seq[common.StreamEvent] {
	return func(yield func(common.StreamEvent) bool) {
		t := &translator{yield: yield, tools: map[int]*toolState{}}
		for frame := range frames {
			if !t.frame(frame) {
				return
			}
		}
		// The stream ended without [DONE]. It counts as complete only if a
		// finish_reason was received; otherwise the stream was cut off and
		// any tool call arguments may be truncated. After a cancel, the
		// caller does not pass the error on.
		if t.stopReason == "" {
			t.fail(common.ErrStreamEndedEarly)
			return
		}
		t.turnDone()
	}
}

// translator is the state of one translateEvents run. Each frame method
// reports whether to read the next frame; it returns false after the last
// event, after an error, and when yield returns false.
type translator struct {
	yield func(common.StreamEvent) bool
	// tools is keyed by tool_call index.
	tools map[int]*toolState
	// toolOrder holds every tool call in start order (for deterministic
	// emission); a new id at a used index adds a second entry for that index.
	toolOrder   []*toolState
	stopReason  string
	usage       *common.Usage
	inReasoning bool
}

// frame handles one SSE frame.
func (t *translator) frame(f common.SSEFrame) bool {
	// A read error keeps its type, so callers can match causes such as
	// common.ErrStreamIdle.
	if f.Err != nil {
		return t.fail(f.Err)
	}
	if f.Data == "" {
		return true
	}
	// [DONE] sentinel: emit accumulated tool calls, then TurnDone.
	if strings.TrimSpace(f.Data) == "[DONE]" {
		t.turnDone()
		return false
	}

	var c chunk
	if err := json.Unmarshal([]byte(f.Data), &c); err != nil {
		return t.fail(fmt.Errorf("openai: parse chunk: %w", err))
	}
	// In-stream error chunk: surface it and stop.
	if c.Error != nil {
		return t.fail(c.Error.err())
	}

	// Capture usage from any chunk that includes it. Some servers send
	// usage in a dedicated empty-choices chunk; others (e.g. LiteLLM)
	// include it alongside a non-empty choices array.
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

	// The reply is complete once it has a finish_reason and a usage count
	// from that chunk or a later one (gohome always asks for usage). Stop
	// reading, so a body that stays open without [DONE] does not keep the
	// stream open. A count from before the finish_reason may not be the
	// final one.
	if t.stopReason != "" && c.Usage != nil {
		t.turnDone()
		return false
	}
	return true
}

// fail sends err as an EventError and ends the stream.
func (t *translator) fail(err error) bool {
	t.yield(common.StreamEvent{Kind: common.EventError, Err: err})
	return false
}

// choice handles one element of a chunk's choices.
func (t *translator) choice(ch chunkChoice) bool {
	if ch.FinishReason != nil && *ch.FinishReason != "" {
		t.stopReason = *ch.FinishReason
	}
	delta := ch.Delta

	// Reasoning content delta: emit thinking events. Servers use either
	// reasoning_content or reasoning; if both are present,
	// reasoning_content wins so text is not duplicated.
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

	// Text delta: emit only when content is non-nil and non-empty.
	if delta.Content != nil && *delta.Content != "" {
		if !t.finishReasoning() {
			return false
		}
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

// toolCallDelta adds a tool_calls element to the call at its index. A
// different non-empty id at a used index starts a new call.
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

// finishReasoning emits EventThinkingDone if still in the reasoning phase.
func (t *translator) finishReasoning() bool {
	if !t.inReasoning {
		return true
	}
	t.inReasoning = false
	return t.yield(common.StreamEvent{Kind: common.EventThinkingDone})
}

// turnDone emits the accumulated tool calls in start order, then
// EventTurnDone.
func (t *translator) turnDone() {
	if !t.finishReasoning() {
		return
	}
	for _, ts := range t.toolOrder {
		// Some local servers send no id. Results are matched to their call
		// by id, so give the call a unique one.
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
