package openai

import (
	"context"
	"errors"
	"iter"
	"slices"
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

// collectEvents drains a StreamEvent channel into a slice.
func collectEvents(ch <-chan common.StreamEvent) []common.StreamEvent {
	var events []common.StreamEvent
	for e := range ch {
		events = append(events, e)
	}
	return events
}

// --- Task 4.4: text deltas ---

func TestTranslateEvents_TextDeltas(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`},
		{Data: `{"id":"c1","choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}`},
		{Data: `{"id":"c1","choices":[{"index":0,"delta":{"content":", world"},"finish_reason":null}]}`},
		{Data: `{"id":"c1","choices":[{"index":0,"delta":{"content":"!"},"finish_reason":null}]}`},
		{Data: `{"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
		{Data: `{"id":"c1","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":15,"total_tokens":25}}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	// expect 3 EventTextDelta + 1 EventTurnDone
	var textDeltas []string
	var turnDone *common.StreamEvent
	for _, e := range events {
		switch e.Kind {
		case common.EventTextDelta:
			textDeltas = append(textDeltas, e.TextDelta)
		case common.EventTurnDone:
			cp := e
			turnDone = &cp
		case common.EventError:
			t.Fatalf("unexpected error event: %v", e.Err)
		}
	}

	expectedDeltas := []string{"Hello", ", world", "!"}
	if len(textDeltas) != len(expectedDeltas) {
		t.Fatalf("expected %d text deltas, got %d: %v", len(expectedDeltas), len(textDeltas), textDeltas)
	}
	for i, want := range expectedDeltas {
		if textDeltas[i] != want {
			t.Errorf("delta %d: got %q, want %q", i, textDeltas[i], want)
		}
	}

	if turnDone == nil {
		t.Fatal("no EventTurnDone received")
	}
}

func TestTranslateEvents_EmptyContentDeltaSkipped(t *testing.T) {
	// The role-announcement delta with content="" must not emit an EventTextDelta.
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`},
		{Data: "[DONE]"},
	}
	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	for _, e := range events {
		if e.Kind == common.EventTextDelta {
			t.Errorf("expected no EventTextDelta for empty content, got one: %q", e.TextDelta)
		}
	}
}

// --- Task 4.5: tool_calls accumulation ---

func TestTranslateEvents_ToolCallsAccumulation(t *testing.T) {
	frames := []common.SSEFrame{
		// first delta: id and name arrive
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_01","type":"function","function":{"name":"read_file","arguments":""}}]},"finish_reason":null}]}`},
		// subsequent deltas: arguments stream in
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":"}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"/tmp\"}"}}]},"finish_reason":null}]}`},
		// finish_reason: tool_calls
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`},
		{Data: `{"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":30,"total_tokens":50}}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var toolDones []common.StreamEvent
	var turnDone *common.StreamEvent
	for _, e := range events {
		switch e.Kind {
		case common.EventToolCallDone:
			toolDones = append(toolDones, e)
		case common.EventTurnDone:
			cp := e
			turnDone = &cp
		case common.EventError:
			t.Fatalf("unexpected error event: %v", e.Err)
		}
	}

	if len(toolDones) != 1 {
		t.Fatalf("expected 1 EventToolCallDone, got %d", len(toolDones))
	}
	td := toolDones[0]
	if td.ToolCallID != "call_01" {
		t.Errorf("ToolCallID: got %q, want call_01", td.ToolCallID)
	}
	if td.ToolName != "read_file" {
		t.Errorf("ToolName: got %q, want read_file", td.ToolName)
	}
	wantArgs := `{"path":"/tmp"}`
	if td.InputJSON != wantArgs {
		t.Errorf("InputJSON: got %q, want %q", td.InputJSON, wantArgs)
	}

	if turnDone == nil {
		t.Fatal("no EventTurnDone received")
	}
	if turnDone.StopReason != "tool_calls" {
		t.Errorf("StopReason: got %q, want tool_calls", turnDone.StopReason)
	}
}

func TestTranslateEvents_MultipleToolCalls(t *testing.T) {
	// Two tool calls with different indices.
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_A","type":"function","function":{"name":"tool_a","arguments":"{\"x\":1}"}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_B","type":"function","function":{"name":"tool_b","arguments":"{\"y\":2}"}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	ids := map[string]string{}
	for _, e := range events {
		if e.Kind == common.EventToolCallDone {
			ids[e.ToolCallID] = e.ToolName
		}
	}

	if ids["call_A"] != "tool_a" {
		t.Errorf("call_A -> tool_a: got %q", ids["call_A"])
	}
	if ids["call_B"] != "tool_b" {
		t.Errorf("call_B -> tool_b: got %q", ids["call_B"])
	}
	if len(ids) != 2 {
		t.Errorf("expected 2 tool calls, got %d", len(ids))
	}
}

// --- Task 4.6: usage + turn done ---

func TestTranslateEvents_UsageOnTurnDone(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"content":"Hi"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
		{Data: `{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":15,"total_tokens":25}}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var turnDone *common.StreamEvent
	for _, e := range events {
		if e.Kind == common.EventTurnDone {
			cp := e
			turnDone = &cp
		}
	}

	if turnDone == nil {
		t.Fatal("no EventTurnDone")
	}
	if turnDone.StopReason != "stop" {
		t.Errorf("StopReason: got %q, want stop", turnDone.StopReason)
	}
	if turnDone.Usage == nil {
		t.Fatal("Usage is nil on TurnDone")
	}
	if turnDone.Usage.InputTokens != 10 {
		t.Errorf("InputTokens: got %d, want 10", turnDone.Usage.InputTokens)
	}
	if turnDone.Usage.OutputTokens != 15 {
		t.Errorf("OutputTokens: got %d, want 15", turnDone.Usage.OutputTokens)
	}
	// Cache tokens not provided by OpenAI; must be 0.
	if turnDone.Usage.CacheReadTokens != 0 || turnDone.Usage.CacheWriteTokens != 0 {
		t.Error("expected zero cache tokens for OpenAI")
	}
}

func TestTranslateEvents_TurnDoneWithoutUsageChunk(t *testing.T) {
	// If no usage chunk arrives before [DONE], TurnDone.Usage should be nil.
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"content":"Hi"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var turnDone *common.StreamEvent
	for _, e := range events {
		if e.Kind == common.EventTurnDone {
			cp := e
			turnDone = &cp
		}
	}

	if turnDone == nil {
		t.Fatal("no EventTurnDone")
	}
	if turnDone.Usage != nil {
		t.Error("expected nil Usage when no usage chunk received")
	}
}

// TestTranslateEvents_UsageWithNonEmptyChoices covers servers (e.g. LiteLLM)
// that send usage alongside a non-empty choices array in the final chunk.
func TestTranslateEvents_UsageWithNonEmptyChoices(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"content":"Hi"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
		{Data: `{"choices":[{"index":0,"delta":{}}],"usage":{"prompt_tokens":18,"completion_tokens":50,"total_tokens":68}}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var turnDone *common.StreamEvent
	for _, e := range events {
		if e.Kind == common.EventTurnDone {
			cp := e
			turnDone = &cp
		}
	}

	if turnDone == nil {
		t.Fatal("no EventTurnDone")
	}
	if turnDone.Usage == nil {
		t.Fatal("Usage is nil -- server sent usage with non-empty choices and it was not captured")
	}
	if turnDone.Usage.InputTokens != 18 {
		t.Errorf("InputTokens: got %d, want 18", turnDone.Usage.InputTokens)
	}
	if turnDone.Usage.OutputTokens != 50 {
		t.Errorf("OutputTokens: got %d, want 50", turnDone.Usage.OutputTokens)
	}
}

// --- Reasoning content (thinking) ---

func TestTranslateEvents_ReasoningThenContent(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"reasoning_content":"Let me"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"reasoning_content":" think"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"content":"Hello!"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var thinkingDeltas []string
	var thinkingDoneCount int
	var textDeltas []string
	var turnDone bool

	for _, e := range events {
		switch e.Kind {
		case common.EventThinkingDelta:
			thinkingDeltas = append(thinkingDeltas, e.ThinkingDelta)
		case common.EventThinkingDone:
			thinkingDoneCount++
		case common.EventTextDelta:
			textDeltas = append(textDeltas, e.TextDelta)
		case common.EventTurnDone:
			turnDone = true
		case common.EventError:
			t.Fatalf("unexpected error: %v", e.Err)
		}
	}

	if len(thinkingDeltas) != 2 {
		t.Fatalf("expected 2 thinking deltas, got %d: %v", len(thinkingDeltas), thinkingDeltas)
	}
	if thinkingDeltas[0] != "Let me" || thinkingDeltas[1] != " think" {
		t.Errorf("thinking deltas: got %v", thinkingDeltas)
	}
	if thinkingDoneCount != 1 {
		t.Errorf("expected 1 EventThinkingDone, got %d", thinkingDoneCount)
	}
	if len(textDeltas) != 1 || textDeltas[0] != "Hello!" {
		t.Errorf("text deltas: got %v", textDeltas)
	}
	if !turnDone {
		t.Error("no EventTurnDone received")
	}
}

func TestTranslateEvents_ReasoningThenToolCalls(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"reasoning_content":"I should read the file"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_01","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"/tmp\"}"}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var thinkingDeltas []string
	var thinkingDoneCount int
	var toolDones []common.StreamEvent

	for _, e := range events {
		switch e.Kind {
		case common.EventThinkingDelta:
			thinkingDeltas = append(thinkingDeltas, e.ThinkingDelta)
		case common.EventThinkingDone:
			thinkingDoneCount++
		case common.EventToolCallDone:
			toolDones = append(toolDones, e)
		case common.EventError:
			t.Fatalf("unexpected error: %v", e.Err)
		}
	}

	if len(thinkingDeltas) != 1 || thinkingDeltas[0] != "I should read the file" {
		t.Errorf("thinking deltas: got %v", thinkingDeltas)
	}
	if thinkingDoneCount != 1 {
		t.Errorf("expected 1 EventThinkingDone, got %d", thinkingDoneCount)
	}
	if len(toolDones) != 1 {
		t.Fatalf("expected 1 tool call done, got %d", len(toolDones))
	}
	if toolDones[0].ToolName != "read_file" {
		t.Errorf("tool name: got %q, want read_file", toolDones[0].ToolName)
	}
}

func TestTranslateEvents_ReasoningOnlyNoContent(t *testing.T) {
	// Stream ends with reasoning but no text content (e.g. hit token limit during reasoning).
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"reasoning_content":"Still thinking..."},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"length"}]}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var thinkingDoneCount int
	var turnDone *common.StreamEvent

	for _, e := range events {
		switch e.Kind {
		case common.EventThinkingDone:
			thinkingDoneCount++
		case common.EventTurnDone:
			cp := e
			turnDone = &cp
		case common.EventError:
			t.Fatalf("unexpected error: %v", e.Err)
		}
	}

	if thinkingDoneCount != 1 {
		t.Errorf("expected 1 EventThinkingDone, got %d", thinkingDoneCount)
	}
	if turnDone == nil {
		t.Fatal("no EventTurnDone received")
	}
	if turnDone.StopReason != "length" {
		t.Errorf("stop reason: got %q, want length", turnDone.StopReason)
	}
}

func TestTranslateEvents_EmptyReasoningContentSkipped(t *testing.T) {
	// Empty reasoning_content should not emit an EventThinkingDelta.
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"reasoning_content":""},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	for _, e := range events {
		if e.Kind == common.EventThinkingDelta {
			t.Errorf("expected no EventThinkingDelta for empty reasoning_content, got: %q", e.ThinkingDelta)
		}
		if e.Kind == common.EventThinkingDone {
			t.Error("expected no EventThinkingDone when no reasoning was emitted")
		}
	}
}

func TestTranslateEvents_CtxCancellationNoLeak(t *testing.T) {
	framesCh := make(chan common.SSEFrame, 8)
	framesCh <- common.SSEFrame{Data: `{"choices":[{"index":0,"delta":{"content":"A"},"finish_reason":null}]}`}
	framesCh <- common.SSEFrame{Data: `{"choices":[{"index":0,"delta":{"content":"B"},"finish_reason":null}]}`}

	ctx, cancel := context.WithCancel(context.Background())
	out := translateEvents(ctx, chanFrames(ctx, framesCh))

	<-out
	<-out
	cancel()
	for range out {
	}
}

// TestTranslateEvents_EOFWithoutDoneOrFinishReason reproduces a truncated tool
// call: the stream ends with no finish_reason and no [DONE]. It must emit an
// error and must not emit the partial tool call as complete.
func TestTranslateEvents_EOFWithoutDoneOrFinishReason(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_01","type":"function","function":{"name":"shell","arguments":""}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"command\": \"rm -rf build"}}]},"finish_reason":null}]}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var gotErr bool
	for _, e := range events {
		switch e.Kind {
		case common.EventToolCallDone:
			t.Errorf("unexpected EventToolCallDone for truncated call: %q", e.InputJSON)
		case common.EventTurnDone:
			t.Error("unexpected EventTurnDone for truncated stream")
		case common.EventError:
			gotErr = true
			if !errors.Is(e.Err, common.ErrStreamEndedEarly) {
				t.Errorf("error = %v, want ErrStreamEndedEarly", e.Err)
			}
		}
	}
	if !gotErr {
		t.Fatal("expected EventError for stream with no finish_reason and no [DONE]")
	}
}

// TestTranslateEvents_EOFWithFinishReasonNoDone verifies that a stream that
// sent a finish_reason but no [DONE] still counts as complete.
func TestTranslateEvents_EOFWithFinishReasonNoDone(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var turnDone *common.StreamEvent
	for _, e := range events {
		switch e.Kind {
		case common.EventTurnDone:
			cp := e
			turnDone = &cp
		case common.EventError:
			t.Fatalf("unexpected error event: %v", e.Err)
		}
	}
	if turnDone == nil {
		t.Fatal("no EventTurnDone received")
	}
	if turnDone.StopReason != "stop" {
		t.Errorf("StopReason: got %q, want stop", turnDone.StopReason)
	}
}

func TestTranslateEvents_ErrorChunk(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"error":{"message":"rate limited upstream","type":"server_error","code":429}}`},
		{Data: "[DONE]"},
	}
	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("want single EventError, got %+v", events)
	}
	if events[0].Err == nil || events[0].Err.Error() != "openai: stream error (server_error/429): rate limited upstream" {
		t.Fatalf("unexpected error: %v", events[0].Err)
	}
}

func TestTranslateEvents_ErrorChunkNoTypeOrCode(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"error":{"message":"boom"}}`},
		{Data: "[DONE]"},
	}
	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))
	if len(events) != 1 || events[0].Err == nil || events[0].Err.Error() != "openai: stream error: boom" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestTranslateEvents_DeltaReasoning(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"reasoning":"think"}}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"reasoning":"A","reasoning_content":"A"}}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`},
		{Data: "[DONE]"},
	}
	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))
	var got string
	for _, e := range events {
		if e.Kind == common.EventThinkingDelta {
			got += e.ThinkingDelta
		}
	}
	if got != "thinkA" {
		t.Fatalf("thinking = %q, want thinkA", got)
	}
}

func TestTranslateEvents_NewIDAtUsedIndex(t *testing.T) {
	frames := []common.SSEFrame{
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_A","type":"function","function":{"name":"tool_a","arguments":"{\"x\":"}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_B","type":"function","function":{"name":"tool_b","arguments":"{\"y\":2}"}}]},"finish_reason":null}]}`},
		{Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`},
		{Data: "[DONE]"},
	}

	events := collectEvents(translateEvents(context.Background(), makeFrames(frames)))

	var calls []common.StreamEvent
	for _, e := range events {
		if e.Kind == common.EventToolCallDone {
			calls = append(calls, e)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 tool calls, got %d", len(calls))
	}
	if calls[0].ToolCallID != "call_A" || calls[0].ToolName != "tool_a" || calls[0].InputJSON != `{"x":1}` {
		t.Errorf("call 0: %+v", calls[0])
	}
	if calls[1].ToolCallID != "call_B" || calls[1].ToolName != "tool_b" || calls[1].InputJSON != `{"y":2}` {
		t.Errorf("call 1: %+v", calls[1])
	}
}

func TestTranslateEvents_TransientErrorChunks(t *testing.T) {
	cases := []struct {
		data string
		want bool
	}{
		{`{"error":{"message":"m","type":"server_error"}}`, true},
		{`{"error":{"message":"m","type":"overloaded_error"}}`, true},
		{`{"error":{"message":"m","code":503}}`, true},
		{`{"error":{"message":"m","code":"500"}}`, true},
		{`{"error":{"message":"m","code":429}}`, true},
		{`{"error":{"message":"m","code":"rate_limit_exceeded"}}`, true},
		{`{"error":{"message":"m","type":"BadRequestError","code":400}}`, false},
		{`{"error":{"message":"m","type":"invalid_request_error","code":"context_length_exceeded"}}`, false},
		{`{"error":{"message":"m"}}`, false},
	}
	for _, c := range cases {
		events := collectEvents(translateEvents(context.Background(), makeFrames([]common.SSEFrame{{Data: c.data}, {Data: "[DONE]"}})))
		if len(events) != 1 || events[0].Kind != common.EventError {
			t.Fatalf("%s: want single EventError, got %+v", c.data, events)
		}
		if got := common.RetryableStreamError(events[0].Err); got != c.want {
			t.Errorf("%s: retryable = %v, want %v", c.data, got, c.want)
		}
	}
}
