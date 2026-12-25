package agent

import (
	"context"
	"slices"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
)

func TestTurn_StopReasonNotice(t *testing.T) {
	cases := []struct {
		reason string
		want   []string
	}{
		{"", nil},
		{"end_turn", nil},
		{"stop", nil},
		{"stop_sequence", nil},
		{"eos_token", nil},
		{"tool_use", nil},
		{"tool_calls", nil},
		{"max_tokens", []string{"Response cut off: the model reached its output token limit (max_tokens)."}},
		{"length", []string{"Response cut off: the model reached its output token limit (length)."}},
		{"model_context_window_exceeded", []string{"Response cut off: the context window of the model is full (model_context_window_exceeded)."}},
		{"refusal", []string{"Response cut off: the model refused to answer, or to finish the reply (refusal)."}},
		{"content_filter", []string{"Response cut off: a content filter of the server stopped the reply (content_filter)."}},
		{"new\x1breason", []string{`The model stopped for a reason that gohome does not know: "new\x1breason". The reply may be incomplete.`}},
	}
	for _, tc := range cases {
		for _, text := range []string{"some text", ""} {
			t.Run(tc.reason+"/"+text, func(t *testing.T) {
				want := tc.want
				if text == "" && want == nil {
					want = []string{emptyReplyNotice}
				}
				client := &llmtest.Client{Turns: [][]common.StreamEvent{{
					{Kind: common.EventTextDelta, TextDelta: text},
					{Kind: common.EventTurnDone, StopReason: tc.reason},
				}}}
				fe := &fakeRecorder{}
				a, sess, _ := newTestAgent(t, client, fe)
				if _, err := a.Turn(context.Background(), sess); err != nil {
					t.Fatalf("Turn: %v", err)
				}
				if got := fe.notices(); !slices.Equal(got, want) {
					t.Errorf("notices = %q, want %q", got, want)
				}
			})
		}
	}
}
