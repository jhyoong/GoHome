package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type fakeTool struct {
	name    string
	content string
	isError bool
	panics  bool
}

func (f *fakeTool) Name() string                 { return f.name }
func (f *fakeTool) Description() string          { return "fake tool" }
func (f *fakeTool) InputSchema() json.RawMessage { return json.RawMessage(`{}`) }
func (f *fakeTool) Execute(_ context.Context, _ json.RawMessage) (tools.Result, error) {
	if f.panics {
		panic("intentional panic from fakeTool")
	}
	return tools.Result{Content: f.content, IsError: f.isError}, nil
}

func compileYoloGuard(t *testing.T) *guard.Guard {
	t.Helper()
	wl := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	g := guard.NewGuard(wl, nil, nil)
	g.SetYolo(true)
	return g
}

func askGuard(t *testing.T, fe *fakeRecorder) *guard.Guard {
	t.Helper()
	wl := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	return guard.NewGuard(wl, fe, nil)
}

func newTestAgentWithGuard(t *testing.T, client common.Client, fe *fakeRecorder, g *guard.Guard, reg *tools.Registry) (*Agent, *session.Session) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	w := sessiontest.OpenWriter(t, path)

	sess := session.NewSession("sess-run", dir, "model", "anthropic")
	a := &Agent{
		Tools:    reg,
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(sess, w, client),
		Prompt:   sysprompt.Prompt{Identity: "system"},
	}
	return a, sess
}

func TestRun_ToolDispatch(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "thinking"},
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "tool output"})

	fe := &fakeRecorder{}
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(sess.History) != 3 {
		t.Fatalf("sess.History length: got %d, want 3\n%+v", len(sess.History), sess.History)
	}

	toolMsg := sess.History[1]
	if toolMsg.Role != common.RoleTool {
		t.Errorf("toolMsg.Role: got %v, want RoleTool", toolMsg.Role)
	}
	if len(toolMsg.Content) != 1 {
		t.Fatalf("toolMsg.Content blocks: got %d, want 1", len(toolMsg.Content))
	}
	if toolMsg.Content[0].Kind != common.BlockToolResult {
		t.Errorf("block kind: got %v, want BlockToolResult", toolMsg.Content[0].Kind)
	}
	if toolMsg.Content[0].ToolUseID != "tc1" {
		t.Errorf("ToolUseID: got %q, want tc1", toolMsg.Content[0].ToolUseID)
	}
	if toolMsg.Content[0].ResultText != "tool output" {
		t.Errorf("ResultText: got %q, want %q", toolMsg.Content[0].ResultText, "tool output")
	}

	var sawToolResult bool
	for _, ev := range fe.events {
		if ev.Kind == EventToolResult {
			sawToolResult = true
			if ev.Result == nil {
				t.Error("EventToolResult.Result is nil")
			} else if ev.Result.Content != "tool output" {
				t.Errorf("EventToolResult.Result.Content: got %q", ev.Result.Content)
			}
		}
	}
	if !sawToolResult {
		t.Errorf("no EventToolResult in frontend events")
	}
}

func TestRun_Denied(t *testing.T) {
	const steerMsg = "use X instead"
	cases := []struct {
		name       string
		decision   guard.ApprovalDecision
		stops      bool
		wantResult string
	}{
		{"unknown outcome", guard.ApprovalDecision{Outcome: ""}, true, ""},
		{"deny", guard.ApprovalDecision{Outcome: guard.Deny}, true, ""},
		{"deny steer", guard.ApprovalDecision{Outcome: guard.DenySteer, SteerMessage: steerMsg}, false, "The user denied this call, so it did not run. The user says:\n" + steerMsg},
		{"deny continue", guard.ApprovalDecision{Outcome: guard.DenyContinue}, false, guard.DenyContinueMsg},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := shellCallClient("rm x")
			executed := false
			reg := tools.NewRegistry()
			reg.Register(&trackingTool{
				fakeTool: &fakeTool{name: "shell", content: "should-not-run"},
				executed: &executed,
			})
			fe := &fakeRecorder{approval: tc.decision}
			a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)

			err := a.Run(context.Background(), sess)
			if tc.stops {
				if !errors.Is(err, ErrToolDenied) {
					t.Fatalf("Run: got %v, want ErrToolDenied", err)
				}
				var de *DeniedError
				if !errors.As(err, &de) {
					t.Fatalf("errors.As DeniedError failed: %v", err)
				}
				if de.Tool != "shell" || de.Summary != "rm x" {
					t.Errorf("DeniedError = %+v", de)
				}
				want := `tool call denied by user: shell "rm x"`
				if err.Error() != want {
					t.Errorf("Error() = %q, want %q", err.Error(), want)
				}
			} else if err != nil {
				t.Fatalf("Run: got %v, want nil", err)
			}

			if executed {
				t.Error("tool was executed despite being denied")
			}

			var found bool
			for _, msg := range sess.History {
				if msg.Role != common.RoleTool {
					continue
				}
				for _, b := range msg.Content {
					if b.ToolUseID != "tc1" {
						continue
					}
					found = true
					if !b.IsError {
						t.Errorf("denied tool result block should have IsError=true")
					}
					if tc.wantResult != "" && b.ResultText != tc.wantResult {
						t.Errorf("result = %q, want %q", b.ResultText, tc.wantResult)
					}
				}
			}
			if !found {
				t.Errorf("no tool result block for tc1 in history after denial")
			}

			wantCalls := 2
			if tc.stops {
				wantCalls = 1
			}
			if len(client.Requests()) != wantCalls {
				t.Errorf("Stream call count: got %d, want %d", len(client.Requests()), wantCalls)
			}
			if tc.stops && fe.count(EventToolDenied) == 0 {
				t.Errorf("no EventToolDenied in frontend events")
			}
		})
	}
}

type trackingTool struct {
	*fakeTool
	executed *bool
}

func (tr *trackingTool) Execute(ctx context.Context, in json.RawMessage) (tools.Result, error) {
	*tr.executed = true
	return tr.fakeTool.Execute(ctx, in)
}

func TestRun_MixedBatch(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-ok", ToolName: "allowed", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc-no", ToolName: "denied", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1}}

	executedAllowed := false
	executedDenied := false

	reg := tools.NewRegistry()
	reg.Register(&trackingTool{
		fakeTool: &fakeTool{name: "allowed", content: "ok"},
		executed: &executedAllowed,
	})
	reg.Register(&trackingTool{
		fakeTool: &fakeTool{name: "denied", content: "should-not-run"},
		executed: &executedDenied,
	})

	callCount := 0
	fe := &fakeRecorder{
		approvalFunc: func(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
			callCount++
			if req.Tool == "allowed" {
				return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
			}
			return guard.ApprovalDecision{Outcome: guard.Deny}, nil
		},
	}

	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)

	runErr := a.Run(context.Background(), sess)
	if !errors.Is(runErr, ErrToolDenied) {
		t.Fatalf("Run: got %v, want ErrToolDenied", runErr)
	}

	if !executedAllowed {
		t.Error("allowed tool was not executed")
	}
	if executedDenied {
		t.Error("denied tool was executed")
	}

	var toolMsg *common.Message
	for i := range sess.History {
		if sess.History[i].Role == common.RoleTool {
			toolMsg = &sess.History[i]
			break
		}
	}
	if toolMsg == nil {
		t.Fatal("no RoleTool message in history")
	}
	if len(toolMsg.Content) != 2 {
		t.Fatalf("RoleTool blocks: got %d, want 2", len(toolMsg.Content))
	}

	if toolMsg.Content[0].IsError {
		t.Errorf("allowed tool result should not be IsError")
	}
	if !toolMsg.Content[1].IsError {
		t.Errorf("denied tool result should be IsError")
	}

	if len(client.Requests()) != 1 {
		t.Errorf("Stream call count: got %d, want 1", len(client.Requests()))
	}
}

func TestRun_PlainDenySkipsLaterCalls(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-1", ToolName: "denied", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc-2", ToolName: "later", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc-3", ToolName: "later", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1}}

	executedLater := false
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "denied", content: "should-not-run"})
	reg.Register(&trackingTool{fakeTool: &fakeTool{name: "later", content: "should-not-run"}, executed: &executedLater})

	var asked []string
	fe := &fakeRecorder{
		approvalFunc: func(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
			asked = append(asked, req.Tool)
			if req.Tool == "denied" {
				return guard.ApprovalDecision{Outcome: guard.Deny}, nil
			}
			return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
		},
	}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)

	if err := a.Run(context.Background(), sess); !errors.Is(err, ErrToolDenied) {
		t.Fatalf("Run: got %v, want ErrToolDenied", err)
	}
	if len(asked) != 1 || asked[0] != "denied" {
		t.Errorf("approval asked for %v, want only the denied call", asked)
	}
	if executedLater {
		t.Error("a call after the plain deny was executed")
	}
	toolMsg := sess.History[len(sess.History)-1]
	if toolMsg.Role != common.RoleTool || len(toolMsg.Content) != 3 {
		t.Fatalf("last message = %+v, want a tool message with 3 results", toolMsg)
	}
	for _, b := range toolMsg.Content[1:] {
		if !b.IsError || b.ResultText != denySkipMsg {
			t.Errorf("result for %s = %q (error %v), want %q", b.ToolUseID, b.ResultText, b.IsError, denySkipMsg)
		}
	}
}

type spyContextTool struct {
	onExecute func(ctx context.Context)
}

func (s *spyContextTool) Name() string                 { return "shell" }
func (s *spyContextTool) Description() string          { return "spy tool" }
func (s *spyContextTool) InputSchema() json.RawMessage { return json.RawMessage(`{}`) }
func (s *spyContextTool) Execute(ctx context.Context, in json.RawMessage) (tools.Result, error) {
	if s.onExecute != nil {
		s.onExecute(ctx)
	}
	return tools.Result{Content: "ok"}, nil
}

func TestDispatchTool_SudoPasswordInContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no sudo password")
	}
	var capturedCtx context.Context
	spy := &spyContextTool{
		onExecute: func(ctx context.Context) {
			capturedCtx = ctx
		},
	}

	reg := tools.NewRegistry()
	reg.Register(spy)

	fe := &fakeRecorder{
		approval: guard.ApprovalDecision{
			Outcome:      guard.AllowOnce,
			SudoPassword: "secret123",
		},
	}
	g := askGuard(t, fe)

	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{"command":"sudo ls"}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if capturedCtx == nil {
		t.Fatal("spy tool was not executed")
	}
	got := tools.SudoPasswordFrom(capturedCtx)
	if got != "secret123" {
		t.Errorf("SudoPasswordFrom = %q, want %q", got, "secret123")
	}
}

func TestDispatchTool_IDsInContext(t *testing.T) {
	var got, gotSession string
	spy := &spyContextTool{onExecute: func(ctx context.Context) {
		got, gotSession = tools.ToolUseIDFrom(ctx), tools.SessionIDFrom(ctx)
	}}
	reg := tools.NewRegistry()
	reg.Register(spy)
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "end_turn"}}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got != "tc1" {
		t.Errorf("ToolUseIDFrom = %q, want tc1", got)
	}
	if gotSession == "" || gotSession != sess.ID {
		t.Errorf("SessionIDFrom = %q, want %q", gotSession, sess.ID)
	}
}

func TestRun_UnknownTool(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-unk", ToolName: "nonexistent", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	reg := tools.NewRegistry()
	fe := &fakeRecorder{}
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	var foundError bool
	for _, msg := range sess.History {
		if msg.Role == common.RoleTool {
			for _, b := range msg.Content {
				if b.IsError {
					foundError = true
				}
			}
		}
	}
	if !foundError {
		t.Errorf("expected IsError tool result for unknown tool")
	}
}

func compileDenylistGuard(t *testing.T, patterns []string) *guard.Guard {
	t.Helper()
	dl := guard.CompileDenylist(patterns)
	wl := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	g := guard.NewGuard(wl, nil, dl)
	g.SetYolo(true)
	return g
}

func toolUseTurn(id, tool, input string) []common.StreamEvent {
	return []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: id, ToolName: tool, InputJSON: input},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
}

func finalTurn(text string) []common.StreamEvent {
	return []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: text},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
}

func TestRun_Denylist(t *testing.T) {
	cases := []struct {
		name      string
		tool      string
		turns     [][]common.StreamEvent
		blockedID string
		wantExec  int
	}{
		{
			name:      "blocks shell command",
			tool:      "shell",
			turns:     [][]common.StreamEvent{toolUseTurn("tc-deny", "shell", `{"command":"rm -rf /tmp/foo"}`), finalTurn("ok I will not do that")},
			blockedID: "tc-deny",
			wantExec:  0,
		},
		{
			name:     "non-shell passthrough",
			tool:     "fake",
			turns:    [][]common.StreamEvent{toolUseTurn("tc-ok", "fake", `{}`), finalTurn("done")},
			wantExec: 1,
		},
		{
			name: "agent self corrects",
			tool: "shell",
			turns: [][]common.StreamEvent{
				toolUseTurn("tc-bad", "shell", `{"command":"rm -rf /tmp"}`),
				toolUseTurn("tc-good", "shell", `{"command":"ls /tmp"}`),
				finalTurn("here are the files"),
			},
			blockedID: "tc-bad",
			wantExec:  1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: tc.turns}
			execCount := 0
			reg := tools.NewRegistry()
			reg.Register(&countingTool{
				fakeTool: &fakeTool{name: tc.tool, content: "tool ran"},
				count:    &execCount,
			})
			fe := &fakeRecorder{}
			g := compileDenylistGuard(t, []string{"rm -rf"})
			a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run should succeed (denylist should not halt agent): %v", err)
			}

			if execCount != tc.wantExec {
				t.Errorf("tool execution count: got %d, want %d", execCount, tc.wantExec)
			}
			if len(client.Requests()) != len(tc.turns) {
				t.Errorf("Stream call count: got %d, want %d", len(client.Requests()), len(tc.turns))
			}

			if tc.blockedID != "" {
				var found bool
				for _, msg := range sess.History {
					if msg.Role != common.RoleTool {
						continue
					}
					for _, b := range msg.Content {
						if b.ToolUseID != tc.blockedID {
							continue
						}
						found = true
						if !b.IsError {
							t.Error("denylist result should have IsError=true")
						}
						if !strings.Contains(b.ResultText, "denylist") {
							t.Errorf("result text should mention denylist, got: %q", b.ResultText)
						}
						if strings.Contains(b.ResultText, "denied by user") {
							t.Errorf("result text should NOT say 'denied by user', got: %q", b.ResultText)
						}
					}
				}
				if !found {
					t.Errorf("no tool result found for %s", tc.blockedID)
				}
				if fe.count(EventToolDenied) > 0 {
					t.Error("EventToolDenied should not be emitted for denylist rejections")
				}
			}
		})
	}
}

type countingTool struct {
	*fakeTool
	count *int
}

func (c *countingTool) Execute(ctx context.Context, in json.RawMessage) (tools.Result, error) {
	*c.count++
	return c.fakeTool.Execute(ctx, in)
}

func TestRun_SteerInjection(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "thinking"},
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}

	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}
	steerCh := make(chan string, 1)
	steerCh <- "focus on error handling"

	fe := &fakeRecorder{steerCh: steerCh}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "ok"})
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	err := a.Run(context.Background(), sess)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	found := false
	for _, msg := range sess.History {
		if msg.Role == common.RoleUser {
			for _, b := range msg.Content {
				if b.Text == "focus on error handling" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Error("steer message not found in session history")
	}
	assertSteerDeliveredAfter(t, fe.events, "focus on error handling", EventToolResult)
}

func assertSteerDeliveredAfter(t *testing.T, events []Event, text string, after EventKind) {
	t.Helper()
	idx := -1
	for i, ev := range events {
		if ev.Kind != EventSteerDelivered {
			continue
		}
		if idx != -1 {
			t.Fatalf("more than one EventSteerDelivered")
		}
		if ev.SteerText != text {
			t.Errorf("SteerText = %q, want %q", ev.SteerText, text)
		}
		idx = i
	}
	if idx == -1 {
		t.Fatal("no EventSteerDelivered emitted")
	}
	sawAfter := false
	for _, ev := range events[:idx] {
		if ev.Kind == after {
			sawAfter = true
		}
	}
	if !sawAfter {
		t.Errorf("EventSteerDelivered came before any %s event", after)
	}
	sawText := false
	for _, ev := range events[idx+1:] {
		if ev.Kind == EventTokenDelta {
			sawText = true
		}
	}
	if !sawText {
		t.Error("no reply text after EventSteerDelivered")
	}
}

func TestRun_SteerSkipsRemainingTools(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, finalTurn("steered")}}
	steerCh := make(chan string, 1)
	steerCh <- "stop and do X instead"

	fe := &fakeRecorder{steerCh: steerCh}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "ok"})
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(sess.History) < 4 {
		t.Fatalf("history length = %d, want >= 4", len(sess.History))
	}

	if sess.History[0].Role != common.RoleAssistant {
		t.Errorf("history[0].Role = %v, want assistant", sess.History[0].Role)
	}

	toolMsg := sess.History[1]
	if toolMsg.Role != common.RoleTool {
		t.Fatalf("history[1].Role = %v, want tool", toolMsg.Role)
	}
	if len(toolMsg.Content) != 2 {
		t.Fatalf("tool message has %d blocks, want 2", len(toolMsg.Content))
	}
	if toolMsg.Content[0].ToolUseID != "tc1" {
		t.Errorf("tool block 0 ID = %q, want tc1", toolMsg.Content[0].ToolUseID)
	}
	if toolMsg.Content[0].IsError {
		t.Error("tc1 result should not be error (it was executed)")
	}
	if toolMsg.Content[1].ToolUseID != "tc2" {
		t.Errorf("tool block 1 ID = %q, want tc2", toolMsg.Content[1].ToolUseID)
	}
	if !toolMsg.Content[1].IsError {
		t.Error("tc2 result should be error (skipped due to steer)")
	}
	if toolMsg.Content[1].ResultText != steerSkipMsg {
		t.Errorf("tc2 result text = %q, want %q", toolMsg.Content[1].ResultText, steerSkipMsg)
	}

	if sess.History[2].Role != common.RoleUser {
		t.Errorf("history[2].Role = %v, want user", sess.History[2].Role)
	}
	if sess.History[2].Content[0].Text != "stop and do X instead" {
		t.Errorf("steer text = %q", sess.History[2].Content[0].Text)
	}

	skipEvents := 0
	for _, ev := range fe.events {
		if ev.Kind == EventToolResult && ev.ToolCallID == "tc2" {
			skipEvents++
			if ev.Result == nil || !ev.Result.IsError || ev.Result.Content != "not run: the user sent a new message before this call started. Read it, then call this tool again if it is still needed." {
				t.Errorf("skip event result = %+v", ev.Result)
			}
		}
	}
	if skipEvents != 1 {
		t.Errorf("EventToolResult for tc2 count = %d, want 1", skipEvents)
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

func TestRun_SteerDuringTextOnlyTurn(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "here is my answer"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok redirecting"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	steerCh := make(chan string, 1)
	steerCh <- "actually do Y instead"

	fe := &fakeRecorder{steerCh: steerCh}
	reg := tools.NewRegistry()
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(client.Requests()) != 2 {
		t.Errorf("Stream call count = %d, want 2 (steer should trigger second turn)", len(client.Requests()))
	}

	var found bool
	for _, msg := range sess.History {
		if msg.Role == common.RoleUser {
			for _, b := range msg.Content {
				if b.Text == "actually do Y instead" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Error("steer message not found in session history")
	}
	assertSteerDeliveredAfter(t, fe.events, "actually do Y instead", EventTurnDone)
}

func TestRun_FailedRunMarksHistory(t *testing.T) {
	streamErr := errors.New("HTTP 500: server error")
	tests := []struct {
		name   string
		turns  [][]common.StreamEvent
		before common.Role
	}{
		{
			name:   "first turn fails",
			turns:  [][]common.StreamEvent{{{Kind: common.EventError, Err: streamErr}}},
			before: common.RoleUser,
		},
		{
			name: "turn after tool call fails",
			turns: [][]common.StreamEvent{
				{
					{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
					{Kind: common.EventTurnDone, StopReason: "tool_use"},
				},
				{{Kind: common.EventError, Err: streamErr}},
			},
			before: common.RoleTool,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: tt.turns}
			reg := tools.NewRegistry()
			reg.Register(&fakeTool{name: "fake", content: "ok"})
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), reg)
			sess.History = chat("hello")
			a.State.Writer().Emit(session.SessionStart{ID: sess.ID, StartedAt: sess.StartedAt})
			a.State.Writer().Emit(session.UserMessage{Content: sess.History[0].Content})

			if err := a.Run(context.Background(), sess); !errors.Is(err, streamErr) {
				t.Fatalf("Run err = %v, want %v", err, streamErr)
			}

			check := func(where string, h []common.Message) {
				t.Helper()
				if len(h) < 2 {
					t.Fatalf("%s: history len = %d, want >= 2", where, len(h))
				}
				last := h[len(h)-1]
				if last.Role != common.RoleAssistant {
					t.Fatalf("%s: last role = %q, want assistant", where, last.Role)
				}
				if h[len(h)-2].Role != tt.before {
					t.Errorf("%s: role before marker = %q, want %q", where, h[len(h)-2].Role, tt.before)
				}
				if len(last.Content) != 1 || !strings.Contains(last.Content[0].Text, "Run failed") ||
					!strings.Contains(last.Content[0].Text, "HTTP 500") {
					t.Errorf("%s: marker = %+v", where, last.Content)
				}
			}
			check("memory", sess.History)

			if err := a.State.Writer().Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			loadedSess, err := session.Load(filepath.Join(sess.CWD(), "session.jsonl"))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			loaded := loadedSess.History
			check("loaded", loaded)
		})
	}
}

func TestRun_CancelledRunMarksHistory(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{{Kind: common.EventTextDelta, TextDelta: "x"}}}}
	a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), tools.NewRegistry())
	sess.History = chat("hello")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	if len(sess.History) != 2 {
		t.Fatalf("history len = %d, want 2", len(sess.History))
	}
	assertCancelMarker(t, sess.History, cancelledMarker)
}

func countToolResultLines(t *testing.T, raw, id string) int {
	t.Helper()
	n := 0
	for _, line := range strings.Split(raw, "\n") {
		if line == "" {
			continue
		}
		var ev struct {
			Type      string `json:"type"`
			ToolUseID string `json:"toolUseId"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("decode JSONL line %q: %v", line, err)
		}
		if ev.Type == "tool_result" && ev.ToolUseID == id {
			n++
		}
	}
	return n
}

func shellCallClient(cmd string) *llmtest.Client {
	in, _ := json.Marshal(map[string]string{"command": cmd})
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: string(in)},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	return &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}
}

func TestRunEmitsToolRefused(t *testing.T) {
	client := shellCallClient("rm -rf /tmp/foo")
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "shell", content: "should-not-run"})
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileDenylistGuard(t, []string{"rm -rf"}), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var got []Event
	for _, ev := range fe.events {
		if ev.Kind == EventToolRefused {
			got = append(got, ev)
		}
	}
	if len(got) != 1 {
		t.Fatalf("EventToolRefused count = %d, want 1", len(got))
	}
	ev := got[0]
	if ev.ToolName != "shell" || ev.Summary != "rm -rf /tmp/foo" || ev.ToolCallID != "tc1" || ev.ErrMessage == "" {
		t.Errorf("event = %+v", ev)
	}
	if len(client.Requests()) != 2 {
		t.Errorf("Stream calls = %d, want 2", len(client.Requests()))
	}
}

type cdTool struct{ Sub string }

func (cdTool) Name() string                 { return "cd" }
func (cdTool) Description() string          { return "cd" }
func (cdTool) InputSchema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (c cdTool) Execute(ctx context.Context, _ json.RawMessage) (tools.Result, error) {
	s := tools.SessionFrom(ctx)
	s.SetDir(filepath.Join(s.CWD(), c.Sub))
	return tools.Result{Content: "ok"}, nil
}

func TestRun_ToolResultRecordsShellDir(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "cd", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}
	reg := tools.NewRegistry()
	reg.Register(cdTool{Sub: "sub"})
	a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if err := a.State.Writer().Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(sess.CWD(), "session.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := `"dir":` + strconv.Quote(filepath.Join(sess.CWD(), "sub"))
	if !strings.Contains(string(data), want) {
		t.Errorf("session log has no %s:\n%s", want, data)
	}
}

type stopTool struct{ fakeTool }

func (*stopTool) Execute(context.Context, json.RawMessage) (tools.Result, error) {
	return errorResult("dismissed"), tools.ErrStopRun
}

func TestRun_DenyStopLeavesSteer(t *testing.T) {
	const steer = "steer text"
	cases := []struct {
		name       string
		calls      []string
		steerFirst bool
	}{
		{"one call, steer before the prompt", []string{"fake:t1"}, true},
		{"one call, steer during the prompt", []string{"fake:t1"}, false},
		{"first of two calls, steer before the prompt", []string{"fake:t1", "fake:t2"}, true},
		{"first of two calls, steer during the prompt", []string{"fake:t1", "fake:t2"}, false},
		{"second of three calls, steer during the prompt", []string{"fake:t0", "fake:t1", "fake:t2"}, false},
		{"dismissed question, then a call", []string{"stop:q1", "fake:t2"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", tc.calls...), finalTurn("ok")}}
			steerCh := make(chan string, 1)
			if tc.steerFirst {
				steerCh <- steer
			}
			ap := &approver{deny: []string{"t1"}}
			fe := &fakeRecorder{steerCh: steerCh, approvalFunc: func(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
				if req.ToolUseID == "t1" && !tc.steerFirst {
					steerCh <- steer
				}
				return ap.approve(ctx, req)
			}}
			reg := tools.NewRegistry()
			reg.Register(&fakeTool{name: "fake", content: "ran"})
			reg.Register(&stopTool{fakeTool{name: "stop"}})
			a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)
			a.AddUserMessage(sess, UserInput{Text: "first"})

			if err := a.Run(context.Background(), sess); !errors.Is(err, ErrToolDenied) {
				t.Fatalf("Run: got %v, want ErrToolDenied", err)
			}
			if ev, ok := fe.first(EventSteerDelivered); ok {
				t.Errorf("the stopped run delivered steer %q", ev.SteerText)
			}
			if last := sess.History[len(sess.History)-1]; last.Role != common.RoleTool || len(last.Content) != len(tc.calls) {
				t.Errorf("last message = %+v, want %d tool results", last, len(tc.calls))
			}
			select {
			case got := <-steerCh:
				if got != steer {
					t.Errorf("steer on channel = %q", got)
				}
			default:
				t.Fatal("the stopped run took the steer")
			}

			a.AddUserMessage(sess, UserInput{Text: "next"})
			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("second Run: %v", err)
			}
			msgs := client.Last().Messages
			if last := msgs[len(msgs)-1]; len(last.Content) != 1 || last.Content[0].Text != "next" {
				t.Errorf("last request message = %+v, want only the new one", last)
			}
		})
	}
}

func TestRun_SteerBeforeSecondCallAsksNothing(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", "fake:t1", "fake:t2"), finalTurn("ok")}}
	ap := &approver{deny: []string{"t2"}}
	fe := &fakeRecorder{steerCh: make(chan string, 1), approvalFunc: ap.approve}
	fe.steerCh <- "steer text"
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "ran"})
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !slices.Equal(ap.asked, []string{"t1"}) {
		t.Errorf("asked for %v, want t1 only", ap.asked)
	}
	assertSteerDeliveredAfter(t, fe.events, "steer text", EventToolResult)
	msgs := client.Last().Messages
	if got := lastTextOf(msgs[len(msgs)-1]); got != "steer text" {
		t.Errorf("last request message = %q, want the steer", got)
	}
}

func TestTurn_JoinsUserMessages(t *testing.T) {
	client := &llmtest.Client{Turns: textTurns("ok")}
	a, sess, _ := newTestAgent(t, client, &fakeRecorder{})
	sess.History = []common.Message{textMsg(common.RoleUser, "one"), textMsg(common.RoleUser, "two")}

	if _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	msgs := client.Last().Messages
	if len(msgs) != 1 || len(msgs[0].Content) != 2 {
		t.Errorf("request messages = %+v, want one with both texts", msgs)
	}
	if len(sess.History) != 3 {
		t.Errorf("history has %d messages, want the two user messages kept apart", len(sess.History))
	}
}

func lastTextOf(msg common.Message) string {
	if len(msg.Content) == 0 {
		return ""
	}
	return msg.Content[len(msg.Content)-1].Text
}

func TestRun_UnsavedRuleGivesNoticeAndRunsOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "whitelist.json")
	if err := os.WriteFile(file, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolUseTurn("tc1", "fake", `{}`), finalTurn("done")}}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "tool output"})
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.AllowAlways}}
	g := guard.NewGuard(guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, file), fe, nil)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	if n := fe.notices(); len(n) != 1 || !strings.HasPrefix(n[0], "The rule was not saved, so this call is allowed only once. "+file+": invalid character") {
		t.Errorf("notices = %q, want one with the file and the cause", n)
	}
	if n := fe.count(EventToolStarted); n != 1 {
		t.Errorf("the call ran %d times, want 1", n)
	}
}

func TestRun_UnknownToolIsNotOfferedForApproval(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", "nope:t1"), finalTurn("ok")}}
	fe := &fakeRecorder{}
	fe.approvalFunc = func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		t.Error("the user was asked about a tool that does not exist")
		return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
	}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), tools.NewRegistry())
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := toolResultText(sess.History, "t1"); got != "unknown tool: nope" {
		t.Errorf("result = %q", got)
	}
}
