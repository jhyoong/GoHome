package anthropic

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
)

func ev(event, data string) common.SSEFrame {
	return common.SSEFrame{Event: event, Data: data}
}

func translate(frames ...common.SSEFrame) []common.StreamEvent {
	return slices.Collect(translateEvents(slices.Values(frames)))
}

func TestTranslateEvents_TextDeltas(t *testing.T) {
	events := translate(
		ev("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":", world"}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"!"}}`),
		ev("content_block_stop", `{"type":"content_block_stop","index":0}`),
		ev("message_stop", `{"type":"message_stop"}`),
	)

	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d: %v", len(events), events)
	}

	expectedDeltas := []string{"Hello", ", world", "!"}
	for i, delta := range expectedDeltas {
		if events[i].Kind != common.EventTextDelta {
			t.Errorf("event %d kind: got %q, want EventTextDelta", i, events[i].Kind)
		}
		if events[i].TextDelta != delta {
			t.Errorf("event %d TextDelta: got %q, want %q", i, events[i].TextDelta, delta)
		}
	}

	if events[3].Kind != common.EventTurnDone {
		t.Errorf("last event kind: got %q, want EventTurnDone", events[3].Kind)
	}
}

func TestTranslateEvents_ToolUseAccumulation(t *testing.T) {
	events := translate(
		ev("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_01","name":"read_file","input":{}}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\""}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":":{\"sub\":\"foo\"}}"}}`),
		ev("content_block_stop", `{"type":"content_block_stop","index":0}`),
		ev("message_stop", `{"type":"message_stop"}`),
	)

	want := common.StreamEvent{Kind: common.EventToolCallDone, ToolCallID: "toolu_01", ToolName: "read_file", InputJSON: `{"path":{"sub":"foo"}}`}
	if len(events) != 2 || events[0] != want {
		t.Errorf("events = %+v, want %+v and turn_done", events, want)
	}
	llmtest.TurnDone(t, events)
}

func TestTranslateEvents_ReturnsAtMessageStop(t *testing.T) {
	events := llmtest.CollectOpen(t, translateEvents,
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"A"}}`),
		ev("message_stop", `{"type":"message_stop"}`))
	if len(events) != 2 || events[1].Kind != common.EventTurnDone {
		t.Errorf("events = %+v, want a text delta and EventTurnDone", events)
	}
}

func TestTranslateEvents_UnknownEventIgnored(t *testing.T) {
	events := translate(
		ev("ping", `{}`),
		ev("message_stop", `{"type":"message_stop"}`),
	)

	if len(events) != 1 {
		t.Fatalf("expected 1 event (EventTurnDone), got %d: %v", len(events), events)
	}
	if events[0].Kind != common.EventTurnDone || events[0].Usage == nil {
		t.Errorf("event = %+v, want EventTurnDone with a usage", events[0])
	}
}

func TestTranslateEvents_ThinkingBlock(t *testing.T) {
	events := translate(
		ev("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me reason about this"}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":" step by step."}}`),
		ev("content_block_stop", `{"type":"content_block_stop","index":0}`),
		ev("content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"The answer is 42."}}`),
		ev("content_block_stop", `{"type":"content_block_stop","index":1}`),
		ev("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":20}}`),
		ev("message_stop", `{"type":"message_stop"}`),
	)

	want := []common.StreamEvent{
		{Kind: common.EventThinkingDelta, ThinkingDelta: "Let me reason about this"},
		{Kind: common.EventThinkingDelta, ThinkingDelta: " step by step."},
		{Kind: common.EventThinkingDone},
		{Kind: common.EventTextDelta, TextDelta: "The answer is 42."},
	}
	if len(events) != 5 || !slices.Equal(events[:4], want) {
		t.Errorf("events = %+v, want %+v and turn_done", events, want)
	}
	llmtest.TurnDone(t, events)
}

func TestTranslateEvents_EOFWithoutMessageStop(t *testing.T) {
	events := translate(
		ev("message_start", `{"type":"message_start","message":{"usage":{"input_tokens":10}}}`),
		ev("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`),
	)

	if len(events) == 0 {
		t.Fatal("expected events, got none")
	}
	last := events[len(events)-1]
	if last.Kind != common.EventError {
		t.Fatalf("last event kind: got %q, want EventError", last.Kind)
	}
	if !errors.Is(last.Err, common.ErrStreamEndedEarly) {
		t.Errorf("error: got %v, want ErrStreamEndedEarly", last.Err)
	}
	for _, e := range events {
		if e.Kind == common.EventTurnDone {
			t.Error("unexpected EventTurnDone for a stream with no message_stop")
		}
	}
}

func TestTranslateEvents_RedactedThinking(t *testing.T) {
	events := translate(
		ev("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"opaque=="}}`),
		ev("content_block_stop", `{"type":"content_block_stop","index":0}`),
		ev("content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":""}}`),
		ev("content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"sig-x"}}`),
		ev("content_block_stop", `{"type":"content_block_stop","index":1}`),
		ev("message_stop", `{"type":"message_stop"}`),
	)

	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d: %v", len(events), events)
	}
	if events[0].Kind != common.EventRedactedThinking || events[0].Data != "opaque==" {
		t.Errorf("event 0 = %+v, want EventRedactedThinking with data", events[0])
	}
	if events[1].Kind != common.EventThinkingDone || events[1].Signature != "sig-x" {
		t.Errorf("event 1 = %+v, want EventThinkingDone with signature", events[1])
	}
	if events[2].Kind != common.EventTurnDone {
		t.Errorf("event 2 kind = %q, want EventTurnDone", events[2].Kind)
	}
}

func TestTranslateEvents_Usage(t *testing.T) {
	tests := []struct {
		name         string
		start, delta string
		want         common.Usage
	}{
		{
			name:  "counts from message_start, output from message_delta",
			start: `{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":3}`,
			delta: `{"output_tokens":15}`,
			want:  common.Usage{InputTokens: 10, OutputTokens: 15, CacheReadTokens: 2, CacheWriteTokens: 3},
		},
		{
			name:  "counts in message_delta",
			start: `{"input_tokens":0,"output_tokens":1}`,
			delta: `{"input_tokens":100,"cache_creation_input_tokens":30,"cache_read_input_tokens":20,"output_tokens":15}`,
			want:  common.Usage{InputTokens: 100, OutputTokens: 15, CacheReadTokens: 20, CacheWriteTokens: 30},
		},
		{
			name:  "repeated in message_delta not doubled",
			start: `{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":3}`,
			delta: `{"input_tokens":10,"cache_read_input_tokens":2,"cache_creation_input_tokens":3,"output_tokens":15}`,
			want:  common.Usage{InputTokens: 10, OutputTokens: 15, CacheReadTokens: 2, CacheWriteTokens: 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := translate(
				ev("message_start", `{"type":"message_start","message":{"id":"msg_01","role":"assistant","content":[],"usage":`+tt.start+`}}`),
				ev("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":`+tt.delta+`}`),
				ev("message_stop", `{"type":"message_stop"}`),
			)
			if len(events) != 1 {
				t.Fatalf("expected 1 event, got %d: %+v", len(events), events)
			}
			done := llmtest.TurnDone(t, events)
			if done.StopReason != "end_turn" {
				t.Errorf("StopReason: got %q, want end_turn", done.StopReason)
			}
			if done.Usage == nil || *done.Usage != tt.want {
				t.Errorf("Usage = %+v, want %+v", done.Usage, tt.want)
			}
		})
	}
}

func TestTranslateEvents_TransientErrors(t *testing.T) {
	cases := map[string]bool{
		"api_error":             true,
		"rate_limit_error":      true,
		"overloaded_error":      true,
		"invalid_request_error": false,
		"authentication_error":  false,
	}
	for typ, want := range cases {
		data := `{"type":"error","error":{"type":"` + typ + `","message":"x"}}`
		events := translate(ev("error", data))
		if len(events) != 1 || events[0].Kind != common.EventError {
			t.Fatalf("%s: expected one error event, got %v", typ, events)
		}
		if got := common.RetryableStreamError(events[0].Err); got != want {
			t.Errorf("%s: retryable = %v, want %v", typ, got, want)
		}
		if got := errors.Is(events[0].Err, common.ErrOverloaded); got != (typ == "overloaded_error") {
			t.Errorf("%s: wraps ErrOverloaded = %v", typ, got)
		}
		if !strings.Contains(events[0].Err.Error(), data) {
			t.Errorf("%s: error %q does not keep the server text", typ, events[0].Err)
		}
	}
}

func TestTranslateEvents_ToolCallWithoutBlockStop(t *testing.T) {
	start := ev("content_block_start", `{"index":1,"content_block":{"type":"tool_use","id":"toolu_01","name":"shell"}}`)
	half := ev("content_block_delta", `{"index":1,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"rm -rf build"}}`)
	rest := ev("content_block_delta", `{"index":1,"delta":{"type":"input_json_delta","partial_json":"/tmp\"}"}}`)
	end := func(reason string) []common.SSEFrame {
		return []common.SSEFrame{ev("message_delta", `{"delta":{"stop_reason":"`+reason+`"}}`), ev("message_stop", `{}`)}
	}
	cases := []struct {
		name   string
		frames []common.SSEFrame
		reason string
		want   string
	}{
		{"finished call", []common.SSEFrame{start, half, rest}, "tool_use", `{"command":"rm -rf build/tmp"}`},
		{"half call", []common.SSEFrame{start, half}, "tool_use", ""},
		{"no input yet", []common.SSEFrame{start}, "tool_use", ""},
		{"half call at the token limit", []common.SSEFrame{start, half}, "max_tokens", `{"command":"rm -rf build`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := translate(append(tc.frames, end(tc.reason)...)...)
			if tc.want == "" {
				if len(events) != 1 || events[0].Kind != common.EventError || common.RetryableStreamError(events[0].Err) {
					t.Fatalf("events = %+v, want only an error that is not retried", events)
				}
				return
			}
			if got := llmtest.TurnDone(t, events).StopReason; got != tc.reason {
				t.Errorf("stop reason = %q, want %q", got, tc.reason)
			}
			if len(events) != 2 || events[0].Kind != common.EventToolCallDone || events[0].ToolCallID != "toolu_01" || events[0].InputJSON != tc.want {
				t.Errorf("events = %+v, want the tool call with input %q", events, tc.want)
			}
		})
	}
}

func TestTranslateEvents_OpenToolCallsKeepTheirOrder(t *testing.T) {
	var frames []common.SSEFrame
	want := []string{"a", "b", "c", "d", "e"}
	for i, id := range want {
		frames = append(frames,
			ev("content_block_start", fmt.Sprintf(`{"index":%d,"content_block":{"type":"tool_use","id":%q,"name":"shell"}}`, i, id)),
			ev("content_block_delta", fmt.Sprintf(`{"index":%d,"delta":{"type":"input_json_delta","partial_json":"{}"}}`, i)))
	}
	var got []string
	for _, e := range translate(append(frames, ev("message_stop", `{}`))...) {
		if e.Kind == common.EventToolCallDone {
			got = append(got, e.ToolCallID)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("tool calls = %q, want %q", got, want)
	}
}

func TestTranslateEvents_SecondMessageDelta(t *testing.T) {
	done := llmtest.TurnDone(t, translate(
		ev("message_delta", `{"delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":20}}`),
		ev("message_delta", `{"delta":{},"usage":{"input_tokens":7}}`),
		ev("message_stop", `{}`),
	))
	if done.StopReason != "max_tokens" || *done.Usage != (common.Usage{InputTokens: 7, OutputTokens: 20}) {
		t.Errorf("turn done = %+v (usage %+v), want max_tokens, 7 in and 20 out", done, done.Usage)
	}
}
