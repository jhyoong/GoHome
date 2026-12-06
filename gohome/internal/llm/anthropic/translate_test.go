package anthropic

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// makeFrames yields frames in order, as common.SSEFrames would.
func makeFrames(frames []common.SSEFrame) iter.Seq[common.SSEFrame] {
	return slices.Values(frames)
}

// chanFrames yields frames from ch until ctx ends, like a body read that
// blocks until the request is cancelled.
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

func collectEvents(ch <-chan common.StreamEvent) []common.StreamEvent {
	var events []common.StreamEvent
	for e := range ch {
		events = append(events, e)
	}
	return events
}

func TestTranslateEvents_TextDeltas(t *testing.T) {
	frames := []common.SSEFrame{
		{Event: "content_block_start", Data: `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":", world"}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"!"}}`},
		{Event: "content_block_stop", Data: `{"type":"content_block_stop","index":0}`},
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	// expect 3 EventTextDelta then 1 EventTurnDone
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
	frames := []common.SSEFrame{
		{Event: "content_block_start", Data: `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_01","name":"read_file","input":{}}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\""}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":":{\"sub\":\"foo\"}}"}}`},
		{Event: "content_block_stop", Data: `{"type":"content_block_stop","index":0}`},
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	// expect zero EventTextDelta, one EventToolCallDone, one EventTurnDone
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

func TestTranslateEvents_UsageOnTurnDone(t *testing.T) {
	frames := []common.SSEFrame{
		{Event: "message_start", Data: `{"type":"message_start","message":{"id":"msg_01","role":"assistant","model":"claude-3-5-haiku-20241022","content":[],"stop_reason":null,"usage":{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":3}}}`},
		{Event: "message_delta", Data: `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":15}}`},
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}

	e := events[0]
	if e.Kind != common.EventTurnDone {
		t.Fatalf("event kind: got %q, want EventTurnDone", e.Kind)
	}
	if e.StopReason != "end_turn" {
		t.Errorf("StopReason: got %q, want %q", e.StopReason, "end_turn")
	}
	if e.Usage == nil {
		t.Fatal("Usage is nil")
	}
	if e.Usage.InputTokens != 10 {
		t.Errorf("InputTokens: got %d, want 10", e.Usage.InputTokens)
	}
	if e.Usage.OutputTokens != 15 {
		t.Errorf("OutputTokens: got %d, want 15", e.Usage.OutputTokens)
	}
	if e.Usage.CacheReadTokens != 2 {
		t.Errorf("CacheReadTokens: got %d, want 2", e.Usage.CacheReadTokens)
	}
	if e.Usage.CacheWriteTokens != 3 {
		t.Errorf("CacheWriteTokens: got %d, want 3", e.Usage.CacheWriteTokens)
	}
}

// TestTranslateEvents_CtxCancellationNoLeak verifies that cancelling the context
// causes the output channel to close promptly without hanging.
func TestTranslateEvents_CtxCancellationNoLeak(t *testing.T) {
	// Use a buffered frames channel; leave it open so the goroutine would
	// otherwise block waiting for more frames.
	framesCh := make(chan common.SSEFrame, 8)

	// Send two text_delta frames that each produce exactly one StreamEvent.
	framesCh <- common.SSEFrame{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"A"}}`}
	framesCh <- common.SSEFrame{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"B"}}`}

	ctx, cancel := context.WithCancel(context.Background())
	out := translateEvents(ctx, chanFrames(ctx, framesCh))

	// Drain the two events produced by the two frames.
	<-out
	<-out

	// Now cancel. The goroutine is blocked reading the next frame.
	cancel()

	// Drain whatever remains until the channel closes.
	for range out {
	}
	// Reaching here means the goroutine exited — no leak.
}

// TestTranslateEvents_UnknownEventIgnored verifies that an unknown event type
// (e.g. "ping") produces no StreamEvent.
func TestTranslateEvents_UnknownEventIgnored(t *testing.T) {
	frames := []common.SSEFrame{
		{Event: "ping", Data: `{}`},
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	// Only EventTurnDone should be emitted; ping must be ignored.
	if len(events) != 1 {
		t.Fatalf("expected 1 event (EventTurnDone), got %d: %v", len(events), events)
	}
	if events[0].Kind != common.EventTurnDone {
		t.Errorf("event kind: got %q, want EventTurnDone", events[0].Kind)
	}
}

func TestTranslateEvents_ThinkingBlock(t *testing.T) {
	frames := []common.SSEFrame{
		{Event: "content_block_start", Data: `{"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me reason about this"}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":" step by step."}}`},
		{Event: "content_block_stop", Data: `{"type":"content_block_stop","index":0}`},
		{Event: "content_block_start", Data: `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"The answer is 42."}}`},
		{Event: "content_block_stop", Data: `{"type":"content_block_stop","index":1}`},
		{Event: "message_delta", Data: `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":20}}`},
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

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

// TestTranslateEvents_MessageStopWithoutMessageDelta verifies that a message_stop
// with no preceding message_delta still emits exactly one EventTurnDone with a
// non-nil Usage (zero-valued tokens are acceptable).
func TestTranslateEvents_MessageStopWithoutMessageDelta(t *testing.T) {
	frames := []common.SSEFrame{
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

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

// TestTranslateEvents_EOFWithoutMessageStop verifies that a stream that ends
// before message_stop emits an EventError instead of ending silently.
func TestTranslateEvents_EOFWithoutMessageStop(t *testing.T) {
	frames := []common.SSEFrame{
		{Event: "message_start", Data: `{"type":"message_start","message":{"usage":{"input_tokens":10}}}`},
		{Event: "content_block_start", Data: `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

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
	frames := []common.SSEFrame{
		{Event: "content_block_start", Data: `{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"opaque=="}}`},
		{Event: "content_block_stop", Data: `{"type":"content_block_stop","index":0}`},
		{Event: "content_block_start", Data: `{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":""}}`},
		{Event: "content_block_delta", Data: `{"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"sig-x"}}`},
		{Event: "content_block_stop", Data: `{"type":"content_block_stop","index":1}`},
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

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
	frames := []common.SSEFrame{
		{Event: "error", Data: `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`},
	}
	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("expected one error event, got %v", events)
	}
	if !errors.Is(events[0].Err, common.ErrOverloaded) {
		t.Errorf("error %v does not wrap ErrOverloaded", events[0].Err)
	}
}

func TestTranslateEvents_OtherErrorNotOverloaded(t *testing.T) {
	frames := []common.SSEFrame{
		{Event: "error", Data: `{"type":"error","error":{"type":"api_error","message":"boom"}}`},
	}
	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("expected one error event, got %v", events)
	}
	if errors.Is(events[0].Err, common.ErrOverloaded) {
		t.Errorf("api_error must not wrap ErrOverloaded")
	}
}

func usageFromFrames(t *testing.T, start, delta string) *common.Usage {
	t.Helper()
	frames := []common.SSEFrame{
		{Event: "message_start", Data: `{"type":"message_start","message":{"id":"msg_01","role":"assistant","content":[],"usage":` + start + `}}`},
		{Event: "message_delta", Data: `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":` + delta + `}`},
		{Event: "message_stop", Data: `{"type":"message_stop"}`},
	}
	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))
	if len(events) != 1 || events[0].Usage == nil {
		t.Fatalf("expected 1 event with usage, got %+v", events)
	}
	return events[0].Usage
}

// Local endpoints send zero input in message_start and the counts in message_delta.
func TestTranslateEvents_UsageCountsInMessageDelta(t *testing.T) {
	u := usageFromFrames(t,
		`{"input_tokens":0,"output_tokens":1}`,
		`{"input_tokens":100,"cache_creation_input_tokens":30,"cache_read_input_tokens":20,"output_tokens":15}`)
	if u.InputTokens != 100 || u.CacheWriteTokens != 30 || u.CacheReadTokens != 20 || u.OutputTokens != 15 {
		t.Errorf("got %+v, want input 100, write 30, read 20, output 15", *u)
	}
}

// The real API may repeat cumulative counts in message_delta; they must not be added.
func TestTranslateEvents_UsageRepeatedInMessageDeltaNotDoubled(t *testing.T) {
	u := usageFromFrames(t,
		`{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":3}`,
		`{"input_tokens":10,"cache_read_input_tokens":2,"cache_creation_input_tokens":3,"output_tokens":15}`)
	if u.InputTokens != 10 || u.CacheWriteTokens != 3 || u.CacheReadTokens != 2 || u.OutputTokens != 15 {
		t.Errorf("got %+v, want input 10, write 3, read 2, output 15", *u)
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
		events := collectEvents(translateEvents(context.Background(), makeFrames([]common.SSEFrame{{Event: "error", Data: data}})))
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
