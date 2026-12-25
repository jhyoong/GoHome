package openai

import (
	"context"
	"encoding/hex"
	"errors"
	"iter"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func translate(data ...string) []common.StreamEvent {
	frames := make([]common.SSEFrame, len(data))
	for i, d := range data {
		frames[i] = common.SSEFrame{Data: d}
	}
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
		`{"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{"content":", world"},"finish_reason":null}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{"content":"!"},"finish_reason":null}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"c1","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":15,"total_tokens":25}}`,
		"[DONE]",
	)

	var textDeltas []string
	for _, e := range events {
		if e.Kind == common.EventTextDelta {
			textDeltas = append(textDeltas, e.TextDelta)
		}
	}
	if want := []string{"Hello", ", world", "!"}; !slices.Equal(textDeltas, want) {
		t.Errorf("text deltas = %q, want %q", textDeltas, want)
	}
	turnDone(t, events)
}

func TestTranslateEvents_ToolCallsAccumulation(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_01","type":"function","function":{"name":"read_file","arguments":""}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"/tmp\"}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`{"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":30,"total_tokens":50}}`,
		"[DONE]",
	)

	var toolDones []common.StreamEvent
	for _, e := range events {
		if e.Kind == common.EventToolCallDone {
			toolDones = append(toolDones, e)
		}
	}
	if len(toolDones) != 1 {
		t.Fatalf("expected 1 EventToolCallDone, got %d", len(toolDones))
	}
	td := toolDones[0]
	if td.ToolCallID != "call_01" || td.ToolName != "read_file" || td.InputJSON != `{"path":"/tmp"}` {
		t.Errorf("tool call = %+v, want call_01 read_file {\"path\":\"/tmp\"}", td)
	}
	if got := turnDone(t, events).StopReason; got != "tool_calls" {
		t.Errorf("StopReason: got %q, want tool_calls", got)
	}
}

func TestTranslateEvents_MultipleToolCalls(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_A","type":"function","function":{"name":"tool_a","arguments":"{\"x\":1}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_B","type":"function","function":{"name":"tool_b","arguments":"{\"y\":2}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		"[DONE]",
	)

	ids := map[string]string{}
	for _, e := range events {
		if e.Kind == common.EventToolCallDone {
			ids[e.ToolCallID] = e.ToolName
		}
	}
	if want := map[string]string{"call_A": "tool_a", "call_B": "tool_b"}; !maps.Equal(ids, want) {
		t.Errorf("tool calls = %v, want %v", ids, want)
	}
}

func TestTranslateEvents_ToolCallWithoutID(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"type":"function","function":{"name":"tool_a","arguments":"{}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"type":"function","function":{"name":"tool_b","arguments":"{}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		"[DONE]",
	)

	var ids []string
	for _, e := range events {
		if e.Kind == common.EventToolCallDone {
			ids = append(ids, e.ToolCallID)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("got %d tool calls, want 2: %+v", len(ids), events)
	}
	for _, id := range ids {
		suffix, ok := strings.CutPrefix(id, "call_")
		if _, err := hex.DecodeString(suffix); !ok || suffix == "" || err != nil {
			t.Errorf("id %q, want call_ followed by hex", id)
		}
	}
	if ids[0] == ids[1] {
		t.Errorf("both tool calls got id %q, want unique ids", ids[0])
	}
}

func TestTranslateEvents_Usage(t *testing.T) {
	tests := []struct {
		name  string
		extra []string
		want  *common.Usage
	}{
		{
			name:  "usage chunk with empty choices",
			extra: []string{`{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":15,"total_tokens":25}}`},
			want:  &common.Usage{InputTokens: 10, OutputTokens: 15},
		},
		{
			name:  "usage with non-empty choices",
			extra: []string{`{"choices":[{"index":0,"delta":{}}],"usage":{"prompt_tokens":18,"completion_tokens":50,"total_tokens":68}}`},
			want:  &common.Usage{InputTokens: 18, OutputTokens: 50},
		},
		{name: "no usage chunk", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := []string{
				`{"choices":[{"index":0,"delta":{"content":"Hi"},"finish_reason":null}]}`,
				`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			}
			data = append(append(data, tt.extra...), "[DONE]")
			done := turnDone(t, translate(data...))
			if done.StopReason != "stop" {
				t.Errorf("StopReason: got %q, want stop", done.StopReason)
			}
			switch {
			case tt.want == nil && done.Usage != nil:
				t.Errorf("Usage = %+v, want nil", *done.Usage)
			case tt.want != nil && done.Usage == nil:
				t.Error("Usage is nil, want the server's counts")
			case tt.want != nil && *done.Usage != *tt.want:
				t.Errorf("Usage = %+v, want %+v", *done.Usage, *tt.want)
			}
		})
	}
}

func TestTranslateEvents_ReasoningThenContent(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning_content":"Let me"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning_content":" think"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"content":"Hello!"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		"[DONE]",
	)

	var thinkingDeltas, textDeltas []string
	var thinkingDoneCount int
	for _, e := range events {
		switch e.Kind {
		case common.EventThinkingDelta:
			thinkingDeltas = append(thinkingDeltas, e.ThinkingDelta)
		case common.EventThinkingDone:
			thinkingDoneCount++
		case common.EventTextDelta:
			textDeltas = append(textDeltas, e.TextDelta)
		}
	}
	if want := []string{"Let me", " think"}; !slices.Equal(thinkingDeltas, want) {
		t.Errorf("thinking deltas = %q, want %q", thinkingDeltas, want)
	}
	if thinkingDoneCount != 1 {
		t.Errorf("expected 1 EventThinkingDone, got %d", thinkingDoneCount)
	}
	if want := []string{"Hello!"}; !slices.Equal(textDeltas, want) {
		t.Errorf("text deltas = %q, want %q", textDeltas, want)
	}
	turnDone(t, events)
}

func TestTranslateEvents_ReasoningThenToolCalls(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"reasoning_content":"I should read the file"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_01","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"/tmp\"}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		"[DONE]",
	)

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
		}
	}
	if want := []string{"I should read the file"}; !slices.Equal(thinkingDeltas, want) {
		t.Errorf("thinking deltas = %q, want %q", thinkingDeltas, want)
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
	events := translate(
		`{"choices":[{"index":0,"delta":{"reasoning_content":"Still thinking..."},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"length"}]}`,
		"[DONE]",
	)

	var thinkingDoneCount int
	for _, e := range events {
		if e.Kind == common.EventThinkingDone {
			thinkingDoneCount++
		}
	}
	if thinkingDoneCount != 1 {
		t.Errorf("expected 1 EventThinkingDone, got %d", thinkingDoneCount)
	}
	if got := turnDone(t, events).StopReason; got != "length" {
		t.Errorf("stop reason: got %q, want length", got)
	}
}

func TestTranslateEvents_EmptyReasoningContentSkipped(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"reasoning_content":""},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		"[DONE]",
	)

	for _, e := range events {
		if e.Kind == common.EventThinkingDelta {
			t.Errorf("expected no EventThinkingDelta for empty reasoning_content, got: %q", e.ThinkingDelta)
		}
		if e.Kind == common.EventThinkingDone {
			t.Error("expected no EventThinkingDone when no reasoning was emitted")
		}
	}
}

func TestTranslateEvents_EOFWithoutDoneOrFinishReason(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_01","type":"function","function":{"name":"shell","arguments":""}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"command\": \"rm -rf build"}}]},"finish_reason":null}]}`,
	)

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

func TestTranslateEvents_EOFWithFinishReasonNoDone(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	)
	if got := turnDone(t, events).StopReason; got != "stop" {
		t.Errorf("StopReason: got %q, want stop", got)
	}
}

func TestTranslateEvents_EndsAfterFinishAndUsage(t *testing.T) {
	content := `{"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`
	cases := []struct {
		name   string
		frames []string
		want   common.Usage
	}{
		{"usage chunk after finish", []string{content,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":2}}`,
		}, common.Usage{InputTokens: 10, OutputTokens: 2}},
		{"usage in the finish chunk", []string{content,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`,
		}, common.Usage{InputTokens: 10, OutputTokens: 2}},
		{"usage on every chunk", []string{
			`{"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":2}}`,
		}, common.Usage{InputTokens: 10, OutputTokens: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			framesCh := make(chan common.SSEFrame, len(tc.frames))
			for _, d := range tc.frames {
				framesCh <- common.SSEFrame{Data: d}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			events := collectOpen(t, translateEvents(chanFrames(ctx, framesCh)))
			done := turnDone(t, events)
			if done.StopReason != "stop" || done.Usage == nil || *done.Usage != tc.want {
				t.Errorf("turn done = %+v (usage %+v), want stop with %+v", done, done.Usage, tc.want)
			}
		})
	}
}

func TestTranslateEvents_ErrorChunk(t *testing.T) {
	events := translate(
		`{"error":{"message":"rate limited upstream","type":"server_error","code":429}}`,
		"[DONE]",
	)
	if len(events) != 1 || events[0].Kind != common.EventError {
		t.Fatalf("want single EventError, got %+v", events)
	}
	if events[0].Err == nil || events[0].Err.Error() != "openai: stream error (server_error/429): rate limited upstream" {
		t.Fatalf("unexpected error: %v", events[0].Err)
	}
}

func TestTranslateEvents_ErrorChunkNoTypeOrCode(t *testing.T) {
	events := translate(
		`{"error":{"message":"boom"}}`,
		"[DONE]",
	)
	if len(events) != 1 || events[0].Err == nil || events[0].Err.Error() != "openai: stream error: boom" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestTranslateEvents_DeltaReasoning(t *testing.T) {
	events := translate(
		`{"choices":[{"index":0,"delta":{"reasoning":"think"}}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning":"A","reasoning_content":"A"}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		"[DONE]",
	)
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
	events := translate(
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_A","type":"function","function":{"name":"tool_a","arguments":"{\"x\":"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_B","type":"function","function":{"name":"tool_b","arguments":"{\"y\":2}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		"[DONE]",
	)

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
		events := translate(c.data, "[DONE]")
		if len(events) != 1 || events[0].Kind != common.EventError {
			t.Fatalf("%s: want single EventError, got %+v", c.data, events)
		}
		if got := common.RetryableStreamError(events[0].Err); got != c.want {
			t.Errorf("%s: retryable = %v, want %v", c.data, got, c.want)
		}
	}
}

func TestTranslateEvents_DoneWithoutFinishReason(t *testing.T) {
	const (
		text      = `{"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`
		reasoning = `{"choices":[{"index":0,"delta":{"reasoning_content":"hmm"},"finish_reason":null}]}`
		callStart = `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_01","function":{"name":"shell","arguments":""}}]},"finish_reason":null}]}`
		callHalf  = `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"command\": \"rm -rf build"}}]},"finish_reason":null}]}`
		callEnd   = `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"/tmp\"}"}}]},"finish_reason":null}]}`
	)
	cases := []struct {
		name     string
		data     []string
		complete bool
	}{
		{"text", []string{text}, true},
		{"finished tool call", []string{callStart, callHalf, callEnd}, true},
		{"half tool call", []string{callStart, callHalf}, false},
		{"text and a half tool call", []string{text, callStart, callHalf}, false},
		{"tool call with no arguments yet", []string{callStart}, false},
		{"only reasoning", []string{reasoning}, false},
		{"no content", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := translate(append(tc.data, "[DONE]")...)
			if tc.complete {
				turnDone(t, events)
				return
			}
			last := events[len(events)-1]
			if last.Kind != common.EventError || !errors.Is(last.Err, common.ErrStreamEndedEarly) {
				t.Errorf("last event = %+v, want ErrStreamEndedEarly", last)
			}
			for _, e := range events {
				if e.Kind == common.EventToolCallDone {
					t.Errorf("unexpected tool call %q", e.InputJSON)
				}
			}
		})
	}
}

func TestTranslateEvents_ErrorShapes(t *testing.T) {
	cases := []struct {
		name, data, want string
		retryable        bool
	}{
		{"string", `{"error":"model requires more memory"}`, "openai: stream error: model requires more memory", false},
		{"top level", `{"object":"error","message":"context too long"}`, "openai: stream error: context too long", false},
		{"top level with type and code", `{"object":"error","message":"busy","type":"InternalServerError","code":503}`, "openai: stream error (InternalServerError/503): busy", true},
		{"object and error field", `{"object":"error","error":{"message":"boom"}}`, "openai: stream error: boom", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := translate(tc.data, "[DONE]")
			if len(events) != 1 || events[0].Kind != common.EventError || events[0].Err.Error() != tc.want {
				t.Fatalf("events = %+v, want only the error %q", events, tc.want)
			}
			if got := common.RetryableStreamError(events[0].Err); got != tc.retryable {
				t.Errorf("retryable = %v, want %v", got, tc.retryable)
			}
		})
	}
}
