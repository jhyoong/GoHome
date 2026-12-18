package openai

import (
	"context"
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

// translateEvents reads OpenAI SSE frames and converts them to
// common.StreamEvent values. Frames are read in the goroutine that sends the
// events. Frames with no data are skipped, and the [DONE] sentinel ends the
// stream.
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
func translateEvents(ctx context.Context, frames iter.Seq[common.SSEFrame]) <-chan common.StreamEvent {
	ch := make(chan common.StreamEvent, 16)

	go func() {
		defer close(ch)

		// keyed by tool_call index
		tools := map[int]*toolState{}
		// every tool call in start order (for deterministic emission); a new
		// id at a used index adds a second entry for that index
		var toolOrder []*toolState

		var stopReason string
		var usage *common.Usage
		inReasoning := false

		send := func(e common.StreamEvent) bool {
			select {
			case ch <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}

		// finishReasoning emits EventThinkingDone if still in reasoning phase.
		finishReasoning := func() bool {
			if inReasoning {
				inReasoning = false
				return send(common.StreamEvent{Kind: common.EventThinkingDone})
			}
			return true
		}

		// turnDone emits the accumulated tool calls in start order, then
		// EventTurnDone.
		turnDone := func() {
			if !finishReasoning() {
				return
			}
			for _, ts := range toolOrder {
				// Some local servers send no id. Results are matched to their
				// call by id, so give the call a unique one.
				if ts.id == "" {
					ts.id = newToolCallID()
				}
				if !send(common.StreamEvent{
					Kind:       common.EventToolCallDone,
					ToolCallID: ts.id,
					ToolName:   ts.name,
					InputJSON:  string(ts.argsBuf),
				}) {
					return
				}
			}
			send(common.StreamEvent{
				Kind:       common.EventTurnDone,
				StopReason: stopReason,
				Usage:      usage,
			})
		}

		for frame := range frames {
			if ctx.Err() != nil {
				return
			}

			// Read error. It keeps its type, so callers can match causes
			// such as common.ErrStreamIdle.
			if frame.Err != nil {
				send(common.StreamEvent{Kind: common.EventError, Err: frame.Err})
				return
			}
			if frame.Data == "" {
				continue
			}

			// [DONE] sentinel: emit accumulated tool calls, then TurnDone.
			if strings.TrimSpace(frame.Data) == "[DONE]" {
				turnDone()
				return
			}

			// Parse the JSON chunk.
			var c chunk
			if err := json.Unmarshal([]byte(frame.Data), &c); err != nil {
				send(common.StreamEvent{
					Kind: common.EventError,
					Err:  fmt.Errorf("openai: parse chunk: %w", err),
				})
				return
			}

			// In-stream error chunk: surface it and stop.
			if c.Error != nil {
				msg := c.Error.Message
				if msg == "" {
					msg = "unknown error"
				}
				var detail string
				switch {
				case c.Error.Type != "" && c.Error.Code != nil:
					detail = fmt.Sprintf(" (%s/%v)", c.Error.Type, c.Error.Code)
				case c.Error.Type != "":
					detail = fmt.Sprintf(" (%s)", c.Error.Type)
				case c.Error.Code != nil:
					detail = fmt.Sprintf(" (%v)", c.Error.Code)
				}
				err := fmt.Errorf("openai: stream error%s: %s", detail, msg)
				if c.Error.transient() {
					err = common.Transient(err)
				}
				send(common.StreamEvent{Kind: common.EventError, Err: err})
				return
			}

			// Capture usage from any chunk that includes it.
			// Some servers send usage in a dedicated empty-choices chunk;
			// others (e.g. LiteLLM) include it alongside a non-empty choices array.
			if c.Usage != nil {
				usage = &common.Usage{
					InputTokens:  c.Usage.PromptTokens,
					OutputTokens: c.Usage.CompletionTokens,
				}
			}

			// Process each choice.
			for _, choice := range c.Choices {
				// Capture finish_reason if present.
				if choice.FinishReason != nil && *choice.FinishReason != "" {
					stopReason = *choice.FinishReason
				}

				delta := choice.Delta

				// Reasoning content delta: emit thinking events.
				// Servers use either reasoning_content or reasoning; if both
				// are present, reasoning_content wins so text is not duplicated.
				reasoning := delta.ReasoningContent
				if reasoning == nil || *reasoning == "" {
					reasoning = delta.Reasoning
				}
				if reasoning != nil && *reasoning != "" {
					inReasoning = true
					if !send(common.StreamEvent{
						Kind:          common.EventThinkingDelta,
						ThinkingDelta: *reasoning,
					}) {
						return
					}
				}

				// Text delta: emit only when content is non-nil and non-empty.
				if delta.Content != nil && *delta.Content != "" {
					if !finishReasoning() {
						return
					}
					if !send(common.StreamEvent{
						Kind:      common.EventTextDelta,
						TextDelta: *delta.Content,
					}) {
						return
					}
				}

				// Tool call deltas: accumulate by index.
				for _, tc := range delta.ToolCalls {
					ts, exists := tools[tc.Index]
					// A different non-empty id at a used index is a new call.
					if !exists || (tc.ID != "" && ts.id != "" && tc.ID != ts.id) {
						ts = &toolState{}
						tools[tc.Index] = ts
						toolOrder = append(toolOrder, ts)
					}
					if tc.ID != "" {
						ts.id = tc.ID
					}
					if tc.Function.Name != "" {
						ts.name = tc.Function.Name
					}
					ts.argsBuf = append(ts.argsBuf, []byte(tc.Function.Arguments)...)
				}
			}

			// The reply is complete once it has a finish_reason and a usage
			// count from that chunk or a later one (gohome always asks for
			// usage). Stop reading, so a body that stays open without [DONE]
			// does not keep the channel open. A count from before the
			// finish_reason may not be the final one.
			if stopReason != "" && c.Usage != nil {
				turnDone()
				return
			}
		}

		// The stream ended without [DONE]. It counts as complete only if a
		// finish_reason was received; otherwise the stream was cut off and
		// any tool call arguments may be truncated.
		if ctx.Err() != nil {
			return
		}
		if stopReason == "" {
			send(common.StreamEvent{Kind: common.EventError, Err: common.ErrStreamEndedEarly})
			return
		}
		turnDone()
	}()

	return ch
}
