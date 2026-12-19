package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// TestRun_CancelMidTurn verifies that:
//   - Run returns context.Canceled when the context is cancelled mid-turn.
//   - The Frontend receives EventTurnDone with StopReason "cancelled".
//
// Run is NOT responsible for emitting session_end — that is the writer owner's
// job (cmd/gohome/main.go for the parent, agent.Spawn for child writers).
func TestRun_CancelMidTurn(t *testing.T) {
	client, started := llmtest.Blocking(t)

	sess := session.NewSession("sess-cancel", t.TempDir(), "model", "anthropic")
	fe := &fakeRecorder{}

	g := compileYoloGuard(t)

	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(sess, nil, client), // Run never emits session_end; no writer needed here
		Prompt:   sysprompt.Prompt{Identity: "system"},
	}

	ctx, cancel := context.WithCancel(context.Background())

	// Cancel once the stream is open, so the cancel lands mid-turn.
	go func() {
		<-started
		cancel()
	}()

	err := a.Run(ctx, sess)
	if err != context.Canceled {
		t.Errorf("Run error: got %v, want context.Canceled", err)
	}

	// Frontend must have seen a turn_done with StopReason "cancelled".
	var sawCancelledTurnDone bool
	for _, ev := range fe.events {
		if ev.Kind == EventTurnDone && ev.StopReason == "cancelled" {
			sawCancelledTurnDone = true
		}
	}
	if !sawCancelledTurnDone {
		t.Errorf("frontend did not receive EventTurnDone{StopReason:'cancelled'}; events: %+v", fe.events)
	}
}

// cancellingTool cancels the run context when executed and counts its runs.
// afterCancel, when set, runs right after the cancel.
type cancellingTool struct {
	cancel      context.CancelFunc
	afterCancel func()
	runs        int
}

func (c *cancellingTool) Name() string                 { return "write" }
func (c *cancellingTool) Description() string          { return "cancelling tool" }
func (c *cancellingTool) InputSchema() json.RawMessage { return json.RawMessage(`{}`) }
func (c *cancellingTool) Execute(_ context.Context, _ json.RawMessage) (tools.Result, error) {
	c.runs++
	c.cancel()
	if c.afterCancel != nil {
		c.afterCancel()
	}
	return tools.Result{Content: "written"}, nil
}

// TestRun_CancelBetweenToolCalls verifies that a cancel during the first of
// two whitelisted calls stops the second one. Both calls get a result so the
// history stays valid, and Run returns context.Canceled.
func TestRun_CancelBetweenToolCalls(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1}}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tool := &cancellingTool{cancel: cancel}
	reg := tools.NewRegistry()
	reg.Register(tool)

	wl, err := guard.Compile(guard.WhitelistFile{Tools: []string{"write"}}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard.Compile: %v", err)
	}
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, guard.NewGuard(wl, nil, nil), reg)

	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: got %v, want context.Canceled", err)
	}
	if tool.runs != 1 {
		t.Errorf("tool runs: got %d, want 1", tool.runs)
	}
	if len(client.Requests()) != 1 {
		t.Errorf("Stream calls: got %d, want 1", len(client.Requests()))
	}

	last := sess.History[len(sess.History)-1]
	if last.Role != common.RoleTool || len(last.Content) != 2 {
		t.Fatalf("last message: got role %v with %d blocks, want RoleTool with 2", last.Role, len(last.Content))
	}
	if got := last.Content[0]; got.ToolUseID != "tc1" || got.ResultText != "written" || got.IsError {
		t.Errorf("tc1 result: %+v", got)
	}
	if got := last.Content[1]; got.ToolUseID != "tc2" || got.ResultText != "skipped: cancelled" || !got.IsError {
		t.Errorf("tc2 result: %+v", got)
	}

	if err := a.State.Writer().Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(sess.CWD(), "session.jsonl"))
	if err != nil {
		t.Fatalf("read jsonl: %v", err)
	}
	if got := countToolResultLines(t, string(raw), "tc2"); got != 1 {
		t.Errorf("tool_result lines for tc2 = %d, want 1\n%s", got, raw)
	}
}

// TestRun_CancelledRunLeavesSteer verifies that a run cancelled during a
// tool call does not take a steer sent after the cancel (follow-up 70). That
// steer is meant for the next run: it stays on the channel, and the
// cancelled run reports no EventSteerDelivered.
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
	tool := &cancellingTool{cancel: cancel, afterCancel: func() { steerCh <- "for the next run" }}
	reg := tools.NewRegistry()
	reg.Register(tool)
	fe := &fakeRecorder{steerCh: steerCh}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)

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

// cancelOnStreamClient cancels the run context on every request and returns
// a closed stream, as a cancelled HTTP stream would.
type cancelOnStreamClient struct {
	cancel    context.CancelFunc
	callCount int
}

func (c *cancelOnStreamClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	c.callCount++
	c.cancel()
	ch := make(chan common.StreamEvent)
	close(ch)
	return ch, nil
}

// TestRun_CancelDuringCompaction verifies that Run stops when the context is
// cancelled during the pre-turn compaction (FOLLOWUP #36): no turn is sent,
// the history is unchanged, and Run returns context.Canceled.
func TestRun_CancelDuringCompaction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	client := &cancelOnStreamClient{cancel: cancel}
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
	ms := a.State.ModelSettings()
	ms.ContextWindow = 1000
	a.State.SetModelSettings(ms)
	sess.History = compactRunHistory()
	a.markSize(sess, common.Usage{InputTokens: 900})
	before := len(sess.History)

	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: got %v, want context.Canceled", err)
	}
	if client.callCount != 1 {
		t.Fatalf("Stream calls: got %d, want 1 (the compaction only)", client.callCount)
	}
	if len(sess.History) != before {
		t.Errorf("history length: got %d, want %d", len(sess.History), before)
	}
	if ev, ok := fe.first(EventNotice); ok {
		t.Errorf("unexpected notice %q: a cancel is not a compaction failure", ev.Notice)
	}
}
