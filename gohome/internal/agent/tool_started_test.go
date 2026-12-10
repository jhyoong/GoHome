package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func toolRunSequences(id string) [][]common.StreamEvent {
	return [][]common.StreamEvent{
		{
			{Kind: common.EventToolCallDone, ToolCallID: id, ToolName: "shell", InputJSON: `{"command":"ls"}`},
			{Kind: common.EventTurnDone, StopReason: "tool_use"},
		},
		{
			{Kind: common.EventTextDelta, TextDelta: "done"},
			{Kind: common.EventTurnDone, StopReason: "end_turn"},
		},
	}
}

func indexOfKind(evs []Event, kind EventKind) int {
	for i, ev := range evs {
		if ev.Kind == kind {
			return i
		}
	}
	return -1
}

func TestToolStartedEmittedAfterApproval(t *testing.T) {
	client := &llmtest.Client{Turns: toolRunSequences("tc1")}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "shell", content: "out"})
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	s, r := indexOfKind(fe.events, EventToolStarted), indexOfKind(fe.events, EventToolResult)
	if s < 0 || r < 0 || s > r {
		t.Fatalf("tool_started index %d, tool_result index %d; want started before result", s, r)
	}
	ev := fe.events[s]
	if ev.ToolCallID != "tc1" || ev.ToolName != "shell" || ev.InputJSON != `{"command":"ls"}` || ev.SessionID != sess.ID {
		t.Errorf("unexpected tool_started event: %+v", ev)
	}
}

func TestToolStartedNotEmittedWhenDenied(t *testing.T) {
	client := &llmtest.Client{Turns: toolRunSequences("tc2")}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "shell", content: "out"})
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileDenyGuard(t, fe), reg)
	_ = a.Run(context.Background(), sess)
	if i := indexOfKind(fe.events, EventToolStarted); i >= 0 {
		t.Errorf("tool_started emitted for a denied call: %+v", fe.events[i])
	}
}

func TestRetryEmitsRetrying(t *testing.T) {
	fe := &fakeRecorder{}
	a := &Agent{Frontend: fe}
	a.retryNotice("s1")(common.RetryInfo{Retry: 2, MaxRetries: 5, Delay: 4 * time.Second, Err: errors.New("http 503")})
	n, r := indexOfKind(fe.events, EventNotice), indexOfKind(fe.events, EventRetrying)
	if n < 0 || r < 0 {
		t.Fatalf("want notice and retrying events, got %+v", fe.events)
	}
	ev := fe.events[r]
	if ev.RetryAttempt != 2 || ev.RetryMax != 5 || ev.RetryDelay != 4*time.Second || ev.ErrMessage != "http 503" || ev.SessionID != "s1" {
		t.Errorf("unexpected retrying event: %+v", ev)
	}
}
