package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// --- fake tool -----------------------------------------------------------

type fakeTool struct {
	name    string
	content string
	isError bool
	// panics if true
	panics bool
}

func (f *fakeTool) Name() string                 { return f.name }
func (f *fakeTool) Description() string          { return "fake tool" }
func (f *fakeTool) InputSchema() json.RawMessage { return json.RawMessage(`{}`) }
func (f *fakeTool) Execute(_ context.Context, _ json.RawMessage, _ tools.ProgressSink) (tools.Result, error) {
	if f.panics {
		panic("intentional panic from fakeTool")
	}
	return tools.Result{Content: f.content, IsError: f.isError}, nil
}

// compileEmptyGuard returns a Guard in yolo mode (allows everything without prompting).
func compileYoloGuard(t *testing.T) *guard.Guard {
	t.Helper()
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard.Compile: %v", err)
	}
	g := guard.NewGuard(wl, nil, nil) // nil frontend is fine in yolo mode
	g.SetYolo(true)
	return g
}

// compileDenyGuard returns a Guard backed by a frontend that always denies.
func compileDenyGuard(t *testing.T, fe *fakeRecorder) *guard.Guard {
	t.Helper()
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard.Compile: %v", err)
	}
	// Wire the fakeRecorder as the guard.Frontend.
	// fakeRecorder.approval defaults to zero value; Outcome "" maps to unknown_outcome -> deny.
	gfe := &guardFE{fe: fe}
	return guard.NewGuard(wl, gfe, nil)
}

// guardFE bridges fakeRecorder to guard.Frontend.
type guardFE struct{ fe *fakeRecorder }

func (g *guardFE) RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	return g.fe.RequestApproval(ctx, req)
}

// newTestAgentWithGuard creates an Agent with a given guard.
func newTestAgentWithGuard(t *testing.T, client common.Client, fe *fakeRecorder, g *guard.Guard, reg *tools.Registry) (*Agent, *session.Session) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })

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

// TestRun_ToolDispatch verifies the full two-turn loop:
//   - first turn: text + tool_use
//   - second turn: text + end_turn
//   - tool executed, result appended as RoleTool message
//   - Run returns nil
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
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}

	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "tool output"})

	fe := &fakeRecorder{}
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// History: assistant(turn1) + tool_result + assistant(turn2)
	if len(sess.History) != 3 {
		t.Fatalf("sess.History length: got %d, want 3\n%+v", len(sess.History), sess.History)
	}

	// The tool-result message must be RoleTool.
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

	// Frontend should have seen EventToolResult.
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

// TestRun_DeniedTool verifies that when the guard denies, the tool is NOT
// executed, an IsError tool result is appended, and Run returns ErrToolDenied.
func TestRun_DeniedTool(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-deny", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	// No turn2 needed: Run should return ErrToolDenied before calling Stream again.
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1}}

	executed := false
	tracked := &trackingTool{
		fakeTool: &fakeTool{name: "fake", content: "should-not-run"},
		executed: &executed,
	}
	reg := tools.NewRegistry()
	reg.Register(tracked)

	fe := &fakeRecorder{
		approval: guard.ApprovalDecision{Outcome: ""},
	}
	g := compileDenyGuard(t, fe)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	err := a.Run(context.Background(), sess)
	if !errors.Is(err, ErrToolDenied) {
		t.Fatalf("Run: got %v, want ErrToolDenied", err)
	}

	if executed {
		t.Error("tool was executed despite being denied")
	}

	// The tool-result message must exist and be IsError.
	var foundToolMsg bool
	for _, msg := range sess.History {
		if msg.Role == common.RoleTool {
			foundToolMsg = true
			for _, b := range msg.Content {
				if !b.IsError {
					t.Errorf("denied tool result block should have IsError=true")
				}
			}
		}
	}
	if !foundToolMsg {
		t.Errorf("no RoleTool message in history after denial")
	}

	// Verify Run only called Stream once (did not proceed to a second turn).
	if client.callCount != 1 {
		t.Errorf("Stream call count: got %d, want 1", client.callCount)
	}

	// Frontend should have seen EventToolDenied.
	var sawDenied bool
	for _, ev := range fe.events {
		if ev.Kind == EventToolDenied {
			sawDenied = true
		}
	}
	if !sawDenied {
		t.Errorf("no EventToolDenied in frontend events")
	}
}

// trackingTool wraps fakeTool and records whether Execute was called.
type trackingTool struct {
	*fakeTool
	executed *bool
}

func (tr *trackingTool) Execute(ctx context.Context, in json.RawMessage, sink tools.ProgressSink) (tools.Result, error) {
	*tr.executed = true
	return tr.fakeTool.Execute(ctx, in, sink)
}

// TestRun_DenySteer verifies that when the guard returns DenySteer:
//   - the tool is NOT executed
//   - the synthesised tool_result has the steer message as content and IsError true
//   - Run drives a second Turn (the fake client ends with end_turn on turn 2)
func TestRun_DenySteer(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-steer", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}

	executed := false
	tracked := &trackingTool{
		fakeTool: &fakeTool{name: "fake", content: "should-not-run"},
		executed: &executed,
	}
	reg := tools.NewRegistry()
	reg.Register(tracked)

	const steerMsg = "use X instead"
	fe := &fakeRecorder{
		approval: guard.ApprovalDecision{
			Outcome:      guard.DenySteer,
			SteerMessage: steerMsg,
		},
	}
	// Real (non-yolo) guard backed by the fakeRecorder as the guard frontend.
	gfe := &guardFE{fe: fe}
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard.Compile: %v", err)
	}
	g := guard.NewGuard(wl, gfe, nil)

	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if executed {
		t.Error("tool was executed despite DenySteer")
	}

	// Find the RoleTool message and verify steer content + IsError.
	var foundSteer bool
	for _, msg := range sess.History {
		if msg.Role != common.RoleTool {
			continue
		}
		for _, b := range msg.Content {
			if b.ToolUseID == "tc-steer" {
				foundSteer = true
				if !b.IsError {
					t.Errorf("DenySteer result: IsError want true, got false")
				}
				if b.ResultText != steerMsg {
					t.Errorf("DenySteer result: content = %q, want %q", b.ResultText, steerMsg)
				}
			}
		}
	}
	if !foundSteer {
		t.Errorf("no tool result block for tc-steer found in history")
	}

	// Verify Run called Stream twice (second turn end_turn).
	if client.callCount != 2 {
		t.Errorf("Stream call count: got %d, want 2", client.callCount)
	}
}

// TestRun_MixedBatch verifies that when a batch has one approved and one
// plain-denied tool call, Run returns ErrToolDenied but the approved tool
// still executes and both results appear in history.
func TestRun_MixedBatch(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-ok", ToolName: "allowed", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc-no", ToolName: "denied", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1}}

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

	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard.Compile: %v", err)
	}
	gfe := &guardFE{fe: fe}
	g := guard.NewGuard(wl, gfe, nil)

	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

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

	// History should have: assistant (turn1) + tool results.
	// The RoleTool message should have 2 blocks.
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

	// First block (allowed) should not be error.
	if toolMsg.Content[0].IsError {
		t.Errorf("allowed tool result should not be IsError")
	}
	// Second block (denied) should be error.
	if !toolMsg.Content[1].IsError {
		t.Errorf("denied tool result should be IsError")
	}

	// Run should NOT have called Stream a second time.
	if client.callCount != 1 {
		t.Errorf("Stream call count: got %d, want 1", client.callCount)
	}
}

// --- spy tool that captures context -----------------------------------------

type spyContextTool struct {
	onExecute func(ctx context.Context)
}

func (s *spyContextTool) Name() string                 { return "spy" }
func (s *spyContextTool) Description() string          { return "spy tool" }
func (s *spyContextTool) InputSchema() json.RawMessage { return json.RawMessage(`{}`) }
func (s *spyContextTool) Execute(ctx context.Context, in json.RawMessage, sink tools.ProgressSink) (tools.Result, error) {
	if s.onExecute != nil {
		s.onExecute(ctx)
	}
	return tools.Result{Content: "ok"}, nil
}

// TestDispatchTool_SudoPasswordInContext verifies that when the guard returns
// a Decision with SudoPassword set, the agent injects it into the tool's
// context so that tools.SudoPasswordFrom can retrieve it.
func TestDispatchTool_SudoPasswordInContext(t *testing.T) {
	// Create a spy tool that captures the context it receives.
	var capturedCtx context.Context
	spy := &spyContextTool{
		onExecute: func(ctx context.Context) {
			capturedCtx = ctx
		},
	}

	reg := tools.NewRegistry()
	reg.Register(spy)

	// Create a guard with a frontend that returns AllowOnce + SudoPassword.
	fe := &fakeRecorder{
		approval: guard.ApprovalDecision{
			Outcome:      guard.AllowOnce,
			SudoPassword: "secret123",
		},
	}
	gfe := &guardFE{fe: fe}
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatal(err)
	}
	g := guard.NewGuard(wl, gfe, nil)

	// Build a minimal agent with the spy tool and guard.
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "spy", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}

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

// TestDispatchTool_ToolUseIDInContext checks that the tool sees the ID of the
// tool_use block it runs for.
func TestDispatchTool_ToolUseIDInContext(t *testing.T) {
	var got string
	spy := &spyContextTool{onExecute: func(ctx context.Context) { got = tools.ToolUseIDFrom(ctx) }}
	reg := tools.NewRegistry()
	reg.Register(spy)
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "spy", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: "end_turn"}}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got != "tc1" {
		t.Errorf("ToolUseIDFrom = %q, want tc1", got)
	}
}

// TestRun_UnknownTool verifies that a tool_use for an unregistered tool name
// produces an IsError result but does not crash Run.
func TestRun_UnknownTool(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-unk", ToolName: "nonexistent", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}

	reg := tools.NewRegistry() // empty — nonexistent is not registered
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

// compileDenylistGuard returns a Guard with a real Denylist and yolo enabled.
// This proves denylist overrides yolo.
func compileDenylistGuard(t *testing.T, patterns []string) *guard.Guard {
	t.Helper()
	dl, err := guard.CompileDenylist(guard.DenylistFile{Shell: patterns})
	if err != nil {
		t.Fatalf("CompileDenylist: %v", err)
	}
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard.Compile: %v", err)
	}
	g := guard.NewGuard(wl, nil, dl)
	g.SetYolo(true)
	return g
}

// TestRun_DenylistBlocksShellCommand verifies that when the denylist blocks a
// shell command:
//   - the tool is NOT executed
//   - the tool result contains the DenyInfo message (not "denied by user")
//   - Run does NOT return ErrToolDenied (agent can self-correct)
//   - the agent continues to a second turn
func TestRun_DenylistBlocksShellCommand(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-deny", ToolName: "shell", InputJSON: `{"command":"rm -rf /tmp/foo"}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok I will not do that"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}

	executed := false
	tracked := &trackingTool{
		fakeTool: &fakeTool{name: "shell", content: "should-not-run"},
		executed: &executed,
	}
	reg := tools.NewRegistry()
	reg.Register(tracked)

	fe := &fakeRecorder{}
	g := compileDenylistGuard(t, []string{"rm -rf"})
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	err := a.Run(context.Background(), sess)
	if err != nil {
		t.Fatalf("Run should succeed (denylist should not halt agent): %v", err)
	}

	if executed {
		t.Error("shell tool was executed despite being denylisted")
	}

	// The tool result should contain the denylist info, not "denied by user".
	var foundToolResult bool
	for _, msg := range sess.History {
		if msg.Role != common.RoleTool {
			continue
		}
		for _, b := range msg.Content {
			if b.ToolUseID == "tc-deny" {
				foundToolResult = true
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
	}
	if !foundToolResult {
		t.Error("no tool result found for tc-deny")
	}

	// Run should have called Stream twice (agent continued to turn 2).
	if client.callCount != 2 {
		t.Errorf("Stream call count: got %d, want 2", client.callCount)
	}

	// Frontend should NOT have seen EventToolDenied.
	for _, ev := range fe.events {
		if ev.Kind == EventToolDenied {
			t.Error("EventToolDenied should not be emitted for denylist rejections")
		}
	}
}

// TestRun_DenylistNonShellPassthrough verifies that the denylist only checks
// shell tool calls. A non-shell tool should pass through even if the denylist
// has patterns that would match its input.
func TestRun_DenylistNonShellPassthrough(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-ok", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}

	executed := false
	tracked := &trackingTool{
		fakeTool: &fakeTool{name: "fake", content: "tool ran"},
		executed: &executed,
	}
	reg := tools.NewRegistry()
	reg.Register(tracked)

	fe := &fakeRecorder{}
	g := compileDenylistGuard(t, []string{"rm -rf"})
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if !executed {
		t.Error("non-shell tool should have been executed despite denylist")
	}
}

// TestRun_DenylistAgentSelfCorrects verifies the full self-correction flow:
// turn 1 requests a denylisted command (blocked), turn 2 requests a safe
// command (allowed), turn 3 ends. The agent completes successfully.
func TestRun_DenylistAgentSelfCorrects(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-bad", ToolName: "shell", InputJSON: `{"command":"rm -rf /tmp"}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-good", ToolName: "shell", InputJSON: `{"command":"ls /tmp"}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn3 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "here are the files"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2, turn3}}

	execCount := 0
	shellTool := &fakeTool{name: "shell", content: "file1.txt\nfile2.txt"}
	reg := tools.NewRegistry()
	reg.Register(&countingTool{
		fakeTool: shellTool,
		count:    &execCount,
	})

	fe := &fakeRecorder{}
	g := compileDenylistGuard(t, []string{"rm -rf"})
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// The shell tool should have been executed exactly once (the safe command).
	if execCount != 1 {
		t.Errorf("shell tool execution count: got %d, want 1", execCount)
	}

	// Stream should have been called 3 times.
	if client.callCount != 3 {
		t.Errorf("Stream call count: got %d, want 3", client.callCount)
	}
}

// countingTool wraps fakeTool and counts Execute calls.
type countingTool struct {
	*fakeTool
	count *int
}

func (c *countingTool) Execute(ctx context.Context, in json.RawMessage, sink tools.ProgressSink) (tools.Result, error) {
	*c.count++
	return c.fakeTool.Execute(ctx, in, sink)
}

// TestRun_SteerInjection verifies that a mid-turn steer message is injected
// into session history between tool results and the next LLM turn.
func TestRun_SteerInjection(t *testing.T) {
	// Turn 1: returns tool_use for "fake" tool.
	turn1 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "thinking"},
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	// Turn 2: returns end_turn (no tools).
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}

	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}
	steerCh := make(chan string, 1)
	steerCh <- "focus on error handling" // pre-load the steer message

	fe := &fakeRecorder{steerCh: steerCh}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "ok"})
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	err := a.Run(context.Background(), sess)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Verify steer message was injected into history.
	// History should be: [assistant+tool_use] [tool_result] [user: steer] [assistant: done]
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
	// The frontend is told after the tool result, at the point the model
	// reads the message.
	assertSteerDeliveredAfter(t, fe.events, "focus on error handling", EventToolResult)
}

// assertSteerDeliveredAfter checks that exactly one EventSteerDelivered with
// text was emitted, that an event of kind after came before it, and that a
// later turn's text came after it.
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

// TestRun_SteerMultiToolCorruption verifies that when a steer arrives between
// two tool calls in a single turn, skip-results are synthesised for remaining
// tools and the steer user message appears AFTER the complete RoleTool message.
func TestRun_SteerMultiToolCorruption(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "steered"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}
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
}

// TestRun_SteerDuringTextOnlyTurn verifies that when the LLM returns a
// text-only turn (no tool calls) and a steer is waiting, the steer is drained
// and injected into history, triggering a follow-up turn.
func TestRun_SteerDuringTextOnlyTurn(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "here is my answer"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok redirecting"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}

	steerCh := make(chan string, 1)
	steerCh <- "actually do Y instead"

	fe := &fakeRecorder{steerCh: steerCh}
	reg := tools.NewRegistry()
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if client.callCount != 2 {
		t.Errorf("Stream call count = %d, want 2 (steer should trigger second turn)", client.callCount)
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
	// Read after the first reply ended: the frontend shows it as a follow-up
	// after that reply, not inside it.
	assertSteerDeliveredAfter(t, fe.events, "actually do Y instead", EventTurnDone)
}

// TestRun_SteerSkipPersistsToolResult verifies that tool calls skipped by a
// steer get a persisted tool_result and an EventToolResult, so the JSONL has
// one tool_result per tool_use and the TUI clears the pending entry.
func TestRun_SteerSkipPersistsToolResult(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "fake", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}
	steerCh := make(chan string, 1)
	steerCh <- "stop"

	fe := &fakeRecorder{steerCh: steerCh}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "ok"})
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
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

// A failed run adds an assistant marker after the unanswered message, keeps
// it in history and persists it, so resume shows it and roles still alternate.
func TestRun_FailedRunMarksHistory(t *testing.T) {
	streamErr := errors.New("HTTP 500: server error")
	tests := []struct {
		name   string
		turns  [][]common.StreamEvent
		before common.Role // role of the message the marker follows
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
			client := &fakeClient{sequences: tt.turns}
			reg := tools.NewRegistry()
			reg.Register(&fakeTool{name: "fake", content: "ok"})
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), reg)
			sess.History = []common.Message{
				{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hello"}}},
			}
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
			_, loaded, err := session.Load(filepath.Join(sess.CWD(), "session.jsonl"))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			check("loaded", loaded)
		})
	}
}

// A cancelled run is not a failure: no marker is added.
func TestRun_CancelledRunNoMarker(t *testing.T) {
	client := &fakeClient{sequences: [][]common.StreamEvent{{{Kind: common.EventTextDelta, TextDelta: "x"}}}}
	a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), tools.NewRegistry())
	sess.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hello"}}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	if len(sess.History) != 1 {
		t.Errorf("history len = %d, want 1", len(sess.History))
	}
}

// countToolResultLines counts tool_result JSONL lines for the given tool use ID.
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

func shellCallClient(cmd string) *fakeClient {
	in, _ := json.Marshal(map[string]string{"command": cmd})
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: string(in)},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	return &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}
}

func TestRunDenyContinue(t *testing.T) {
	client := shellCallClient("rm x")
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "shell", content: "should-not-run"})
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.DenyContinue}}
	a, sess := newTestAgentWithGuard(t, client, fe, compileDenyGuard(t, fe), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: got %v, want nil", err)
	}
	var found bool
	for _, msg := range sess.History {
		for _, b := range msg.Content {
			if msg.Role == common.RoleTool && b.ToolUseID == "tc1" {
				found = true
				if b.ResultText != guard.DenyContinueMsg || !b.IsError {
					t.Errorf("result = %q isError=%v", b.ResultText, b.IsError)
				}
			}
		}
	}
	if !found {
		t.Error("no tool result found")
	}
	if client.callCount != 2 {
		t.Errorf("Stream calls = %d, want 2", client.callCount)
	}
}

func TestRunDenyStopReturnsDeniedError(t *testing.T) {
	client := shellCallClient("rm x")
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "shell", content: "should-not-run"})
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.Deny}}
	a, sess := newTestAgentWithGuard(t, client, fe, compileDenyGuard(t, fe), reg)

	err := a.Run(context.Background(), sess)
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
	if client.callCount != 2 {
		t.Errorf("Stream calls = %d, want 2", client.callCount)
	}
}

// cdTool moves the session's shell folder to Sub.
type cdTool struct{ Sub string }

func (cdTool) Name() string                 { return "cd" }
func (cdTool) Description() string          { return "cd" }
func (cdTool) InputSchema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (c cdTool) Execute(ctx context.Context, _ json.RawMessage, _ tools.ProgressSink) (tools.Result, error) {
	s := tools.SessionFrom(ctx)
	s.SetDir(filepath.Join(s.CWD(), c.Sub))
	return tools.Result{Content: "ok"}, nil
}

// The shell folder is written with the tool result, so a resumed session
// starts in it (follow-up 112).
func TestRun_ToolResultRecordsShellDir(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "cd", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &fakeClient{sequences: [][]common.StreamEvent{turn1, turn2}}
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
