package agent

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func cancellingTool(cancel func()) *fakeTool {
	return &fakeTool{name: "write", run: func(context.Context) (tools.Result, error) {
		cancel()
		return tools.Result{Content: "written"}, nil
	}}
}

func TestRun_CancelBetweenToolCalls(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1}}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tool := cancellingTool(cancel)

	wl := guard.Compile(guard.WhitelistFile{Tools: []string{"write"}}, guard.WhitelistFile{}, "")
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, guard.NewGuard(wl, nil, nil), tool)

	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: got %v, want context.Canceled", err)
	}
	if tool.runs != 1 {
		t.Errorf("tool runs: got %d, want 1", tool.runs)
	}
	if len(client.Requests()) != 1 {
		t.Errorf("Stream calls: got %d, want 1", len(client.Requests()))
	}

	if n := len(sess.History); n < 2 {
		t.Fatalf("history len = %d, want >= 2", n)
	}
	results := sess.History[len(sess.History)-2]
	if results.Role != common.RoleTool || len(results.Content) != 2 {
		t.Fatalf("tool message: got role %v with %d blocks, want RoleTool with 2", results.Role, len(results.Content))
	}
	if got := results.Content[0]; got.ToolUseID != "tc1" || got.ResultText != "written" || got.IsError {
		t.Errorf("tc1 result: %+v", got)
	}
	if got := results.Content[1]; got.ToolUseID != "tc2" || got.ResultText != "skipped: cancelled" || !got.IsError {
		t.Errorf("tc2 result: %+v", got)
	}
	assertCancelMarker(t, sess.History, cancelledMarker)

	raw := sessionFile(t, a, sess)
	if got := countToolResultLines(t, raw, "tc2"); got != 1 {
		t.Errorf("tool_result lines for tc2 = %d, want 1\n%s", got, raw)
	}
}

func TestRun_CancelledRunLeavesSteer(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1}}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	steerCh := make(chan string, 1)
	tool := cancellingTool(func() { cancel(); steerCh <- "for the next run" })
	fe := &fakeRecorder{steerCh: steerCh}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tool)

	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: got %v, want context.Canceled", err)
	}
	select {
	case got := <-steerCh:
		if got != "for the next run" {
			t.Errorf("steer on channel = %q", got)
		}
	default:
		t.Error("the cancelled run took the steer meant for the next run")
	}
	if ev, ok := fe.first(EventSteerDelivered); ok {
		t.Errorf("cancelled run delivered steer %q", ev.SteerText)
	}
}

func TestRun_CancelDuringCompaction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	client := &respondClient{respond: func(common.Request) []common.StreamEvent { cancel(); return nil }}
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t))
	a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
	setWindow(a, 1000)
	sess.History = compactRunHistory()
	a.markSize(sess, common.Usage{InputTokens: 900})
	before := len(sess.History)

	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: got %v, want context.Canceled", err)
	}
	if len(client.requests) != 1 {
		t.Fatalf("Stream calls: got %d, want 1 (the compaction only)", len(client.requests))
	}
	if len(sess.History) != before+1 {
		t.Errorf("history length: got %d, want %d", len(sess.History), before+1)
	}
	assertCancelMarker(t, sess.History, cancelledMarker)
	if ev, ok := fe.first(EventNotice); ok {
		t.Errorf("unexpected notice %q: a cancel is not a compaction failure", ev.Notice)
	}
}

func assertCancelMarker(t *testing.T, hist []common.Message, want string) {
	t.Helper()
	if len(hist) == 0 {
		t.Fatal("history is empty")
	}
	last := hist[len(hist)-1]
	if last.Role != common.RoleAssistant || len(last.Content) != 1 ||
		last.Content[0].Kind != common.BlockText || last.Content[0].Text != want {
		t.Errorf("last message = %+v, want assistant text %q", last, want)
	}
}

func TestRun_NextRequestAfterCancel(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{finalTurn("4")}}
	a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t))
	sess.History = chat("write a long essay")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Run error: got %v, want context.Canceled", err)
	}
	assertCancelMarker(t, sess.History, cancelledMarker)

	a.AddUserMessage(sess, UserInput{Text: "what is 2+2?"})
	mustRun(t, a, sess)
	msgs := client.Last().Messages
	var roles []common.Role
	for _, m := range msgs {
		roles = append(roles, m.Role)
	}
	want := []common.Role{common.RoleUser, common.RoleAssistant, common.RoleUser}
	if !slices.Equal(roles, want) {
		t.Fatalf("request roles = %v, want %v", roles, want)
	}
	if got := msgs[2].Content[0].Text; got != "what is 2+2?" {
		t.Errorf("last user message = %q", got)
	}
}
