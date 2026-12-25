package anthropic

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func ev(event, data string) common.SSEFrame {
	return common.SSEFrame{Event: event, Data: data}
}

func translate(frames ...common.SSEFrame) []common.StreamEvent {
	return slices.Collect(translateEvents(slices.Values(frames)))
}

func turnDone(t *testing.T, events []common.StreamEvent) common.StreamEvent {
	t.Helper()
	var done *common.StreamEvent
	for _, e := range events {
		switch e.Kind {
		case common.EventError:
			t.Fatalf("unexpected error event: %v", e.Err)
		case common.EventTurnDone:
			done = &e
		}
	}
	if done == nil {
		t.Fatal("no EventTurnDone received")
	}
	return *done
}

func chanFrames(ctx context.Context, ch <-chan common.SSEFrame) iter.Seq[common.SSEFrame] {
	return func(yield func(common.SSEFrame) bool) {
		for {
			select {
			case f := <-ch:
				if !yield(f) {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}
}

func collectOpen(t *testing.T, seq iter.Seq[common.StreamEvent]) []common.StreamEvent {
	t.Helper()
	done := make(chan []common.StreamEvent, 1)
	go func() { done <- slices.Collect(seq) }()
	select {
	case events := <-done:
		return events
	case <-time.After(2 * time.Second):
		t.Fatal("events still open after the reply ended")
		return nil
	}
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

	var textDeltas, toolDones, turnDones int
	for _, e := range events {
		switch e.Kind {
		case common.EventTextDelta:
			textDeltas++
		case common.EventToolCallDone:
			toolDones++
			if e.ToolCallID != "toolu_01" {
				t.Errorf("ToolCallID: got %q, want %q", e.ToolCallID, "toolu_01")
			}
			if e.ToolName != "read_file" {
				t.Errorf("ToolName: got %q, want %q", e.ToolName, "read_file")
			}
			wantInput := `{"path":{"sub":"foo"}}`
			if e.InputJSON != wantInput {
				t.Errorf("InputJSON: got %q, want %q", e.InputJSON, wantInput)
			}
		case common.EventTurnDone:
			turnDones++
		}
	}

	if textDeltas != 0 {
		t.Errorf("expected 0 EventTextDelta, got %d", textDeltas)
	}
	if toolDones != 1 {
		t.Errorf("expected 1 EventToolCallDone, got %d", toolDones)
	}
	if turnDones != 1 {
		t.Errorf("expected 1 EventTurnDone, got %d", turnDones)
	}
}

func TestTranslateEvents_ReturnsAtMessageStop(t *testing.T) {
	framesCh := make(chan common.SSEFrame, 8)
	framesCh <- ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"A"}}`)
	framesCh <- ev("message_stop", `{"type":"message_stop"}`)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := collectOpen(t, translateEvents(chanFrames(ctx, framesCh)))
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
	if events[0].Kind != common.EventTurnDone {
		t.Errorf("event kind: got %q, want EventTurnDone", events[0].Kind)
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

	var thinkingDeltas, textDeltas, thinkingDones, turnDones int
	var thinkingText, textText string
	for _, e := range events {
		switch e.Kind {
		case common.EventThinkingDelta:
			thinkingDeltas++
			thinkingText += e.ThinkingDelta
		case common.EventThinkingDone:
			thinkingDones++
		case common.EventTextDelta:
			textDeltas++
			textText += e.TextDelta
		case common.EventTurnDone:
			turnDones++
		}
	}

	if thinkingDeltas != 2 {
		t.Errorf("expected 2 thinking deltas, got %d", thinkingDeltas)
	}
	if thinkingText != "Let me reason about this step by step." {
		t.Errorf("thinking text: got %q", thinkingText)
	}
	if thinkingDones != 1 {
		t.Errorf("expected 1 thinking done, got %d", thinkingDones)
	}
	if textDeltas != 1 {
		t.Errorf("expected 1 text delta, got %d", textDeltas)
	}
	if textText != "The answer is 42." {
		t.Errorf("text: got %q", textText)
	}
	if turnDones != 1 {
		t.Errorf("expected 1 turn done, got %d", turnDones)
	}
}

func TestTranslateEvents_MessageStopWithoutMessageDelta(t *testing.T) {
	events := translate(
		ev("message_stop", `{"type":"message_stop"}`),
	)

	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d: %v", len(events), events)
	}
	e := events[0]
	if e.Kind != common.EventTurnDone {
		t.Errorf("event kind: got %q, want EventTurnDone", e.Kind)
	}
	if e.Usage == nil {
		t.Fatal("Usage must be non-nil even without a preceding message_delta")
	}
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

func TestTranslateEvents_OverloadedError(t *testing.T) {
	events := translate(
		ev("error", `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`),
	)
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("expected one error event, got %v", events)
	}
	if !errors.Is(events[0].Err, common.ErrOverloaded) {
		t.Errorf("error %v does not wrap ErrOverloaded", events[0].Err)
	}
}

func TestTranslateEvents_OtherErrorNotOverloaded(t *testing.T) {
	events := translate(
		ev("error", `{"type":"error","error":{"type":"api_error","message":"boom"}}`),
	)
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("expected one error event, got %v", events)
	}
	if errors.Is(events[0].Err, common.ErrOverloaded) {
		t.Errorf("api_error must not wrap ErrOverloaded")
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
			done := turnDone(t, events)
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
		fails  bool
	}{
		{"finished call", []common.SSEFrame{start, half, rest}, "tool_use", `{"command":"rm -rf build/tmp"}`, false},
		{"half call", []common.SSEFrame{start, half}, "tool_use", "", true},
		{"call with no arguments", []common.SSEFrame{start}, "tool_use", "", false},
		{"half call at the token limit", []common.SSEFrame{start, half}, "max_tokens", `{"command":"rm -rf build`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := translate(append(tc.frames, end(tc.reason)...)...)
			if tc.fails {
				if len(events) != 1 || events[0].Kind != common.EventError || common.RetryableStreamError(events[0].Err) {
					t.Fatalf("events = %+v, want only an error that is not retried", events)
				}
				return
			}
			if got := turnDone(t, events).StopReason; got != tc.reason {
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
	done := turnDone(t, translate(
		ev("message_delta", `{"delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":20}}`),
		ev("message_delta", `{"delta":{},"usage":{"input_tokens":7}}`),
		ev("message_stop", `{}`),
	))
	if done.StopReason != "max_tokens" || *done.Usage != (common.Usage{InputTokens: 7, OutputTokens: 20}) {
		t.Errorf("turn done = %+v (usage %+v), want max_tokens, 7 in and 20 out", done, done.Usage)
	}
}
