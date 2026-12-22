package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// userCancelCtx returns a run context and a func that cancels it as the TUI
// does, with ErrUserCancel.
func userCancelCtx(t *testing.T) (context.Context, func()) {
	t.Helper()
	ctx, cancel := context.WithCancelCause(context.Background())
	t.Cleanup(func() { cancel(nil) })
	return ctx, func() { cancel(ErrUserCancel) }
}

// cancelOnDelta calls cancel at the first streamed text.
func cancelOnDelta(cancel func()) func(Event) {
	return func(ev Event) {
		if ev.Kind == EventTokenDelta {
			cancel()
		}
	}
}

// runCancelled runs a and checks that the run ends with context.Canceled.
func runCancelled(t *testing.T, ctx context.Context, a *Agent, sess *session.Session) {
	t.Helper()
	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: got %v, want context.Canceled", err)
	}
}

// assertCut checks that the message text was removed: the history has
// histLen messages and one EventRewound carries text.
func assertCut(t *testing.T, fe *fakeRecorder, sess *session.Session, histLen int, text string) {
	t.Helper()
	if len(sess.History) != histLen {
		t.Errorf("history = %+v, want %d messages", sess.History, histLen)
	}
	if n := fe.count(EventRewound); n != 1 {
		t.Fatalf("EventRewound count = %d, want 1", n)
	}
	if ev, _ := fe.first(EventRewound); ev.RewoundText != text {
		t.Errorf("RewoundText = %q, want %q", ev.RewoundText, text)
	}
}

// assertNotCut checks that the run was marked cancelled, as ADR-027 says.
func assertNotCut(t *testing.T, fe *fakeRecorder, sess *session.Session, marker string) {
	t.Helper()
	if n := fe.count(EventRewound); n != 0 {
		t.Errorf("EventRewound count = %d, want 0", n)
	}
	assertCancelMarker(t, sess.History, marker)
}

// sessionFile closes the writer of a and returns the session file.
func sessionFile(t *testing.T, a *Agent, sess *session.Session) string {
	t.Helper()
	if err := a.State.Writer().Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := a.State.Writer().Err(); err != nil {
		t.Errorf("writer error: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(sess.CWD(), "session.jsonl"))
	if err != nil {
		t.Fatalf("read session file: %v", err)
	}
	return string(raw)
}

// TestCut_CancelDuringReply: a user cancel while the reply streams removes
// the message and the partial reply from the history and the file, and keeps
// what was there before.
func TestCut_CancelDuringReply(t *testing.T) {
	client, _ := llmtest.Blocking(t)
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{onEmit: cancelOnDelta(cancel)}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.appendUserMessage(sess, userBlocks("earlier", nil))

	a.AddUserMessage(sess, UserInput{Text: "hello"})
	runCancelled(t, ctx, a, sess)

	assertCut(t, fe, sess, 1, "hello")
	raw := sessionFile(t, a, sess)
	if strings.Count(raw, "\n") != 1 || !strings.Contains(raw, "earlier") {
		t.Errorf("session file = %q, want only the earlier message", raw)
	}
}

// TestCut_PlainCancelKeepsMarker: a cancel without the user cause (headless,
// shutdown) keeps the message and the partial reply.
func TestCut_PlainCancelKeepsMarker(t *testing.T) {
	client, _ := llmtest.Blocking(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	fe := &fakeRecorder{onEmit: cancelOnDelta(cancel)}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())

	a.AddUserMessage(sess, UserInput{Text: "hello"})
	runCancelled(t, ctx, a, sess)

	if len(sess.History) != 2 {
		t.Fatalf("history len = %d, want 2", len(sess.History))
	}
	assertNotCut(t, fe, sess, "partial\n\n"+cancelledMarker)
}

// TestCut_NotAfterToolRan: the model must not forget what a tool did.
func TestCut_NotAfterToolRan(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}}}
	ctx, cancel := userCancelCtx(t)
	tool := &cancellingTool{cancel: cancel}
	reg := tools.NewRegistry()
	reg.Register(tool)
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)

	a.AddUserMessage(sess, UserInput{Text: "write it"})
	runCancelled(t, ctx, a, sess)

	if tool.runs != 1 {
		t.Fatalf("tool runs = %d, want 1", tool.runs)
	}
	assertNotCut(t, fe, sess, cancelledMarker)
}

// TestCut_ApprovalPending: a call that waits for approval never ran, so the
// run is cut. The size mark set by the finished turn goes back too.
func TestCut_ApprovalPending(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "write", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use", Usage: &common.Usage{InputTokens: 900}},
	}}}
	ctx, cancel := userCancelCtx(t)
	tool := &cancellingTool{cancel: cancel}
	reg := tools.NewRegistry()
	reg.Register(tool)
	fe := &fakeRecorder{approvalFunc: func(ctx context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		cancel()
		return guard.ApprovalDecision{}, ctx.Err()
	}}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)
	sess.History = chat("earlier", "answer")
	a.markSize(sess, common.Usage{InputTokens: 100})
	before := a.sizeMark

	a.AddUserMessage(sess, UserInput{Text: "write it"})
	runCancelled(t, ctx, a, sess)

	if tool.runs != 0 {
		t.Fatalf("tool runs = %d, want 0", tool.runs)
	}
	assertCut(t, fe, sess, 2, "write it")
	if a.sizeMark != before {
		t.Errorf("sizeMark = %+v, want %+v", a.sizeMark, before)
	}
	if raw := sessionFile(t, a, sess); raw != "" {
		t.Errorf("session file = %q, want empty", raw)
	}
}

// TestCut_NotAfterSteer: a delivered steer is a second message in the run.
func TestCut_NotAfterSteer(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		{{Kind: common.EventThinkingDelta, ThinkingDelta: "hm"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
		{{Kind: common.EventTextDelta, TextDelta: "partial"}},
	}}
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{steerCh: make(chan string, 1), onEmit: cancelOnDelta(cancel)}
	fe.steerCh <- "more"
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())

	a.AddUserMessage(sess, UserInput{Text: "hello"})
	runCancelled(t, ctx, a, sess)

	if n := fe.count(EventSteerDelivered); n != 1 {
		t.Fatalf("EventSteerDelivered count = %d, want 1", n)
	}
	assertNotCut(t, fe, sess, "partial\n\n"+cancelledMarker)
}

// TestCut_NotAfterApprovalMessage: a message typed in the approval prompt
// reaches the model as the tool result, so it counts as a delivered steer.
func TestCut_NotAfterApprovalMessage(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		{
			{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "write", InputJSON: `{}`},
			{Kind: common.EventTurnDone, StopReason: "tool_use"},
		},
		{{Kind: common.EventTextDelta, TextDelta: "partial"}},
	}}
	ctx, cancel := userCancelCtx(t)
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "write"})
	fe := &fakeRecorder{
		approval: guard.ApprovalDecision{Outcome: guard.DenySteer, SteerMessage: "use foo.go instead"},
		onEmit:   cancelOnDelta(cancel),
	}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)

	a.AddUserMessage(sess, UserInput{Text: "write it"})
	runCancelled(t, ctx, a, sess)

	assertNotCut(t, fe, sess, "partial\n\n"+cancelledMarker)
	if raw := sessionFile(t, a, sess); !strings.Contains(raw, "use foo.go instead") {
		t.Errorf("session file lost the typed message: %q", raw)
	}
}

// TestCut_NotAfterCompaction: the recorded history length no longer fits a
// compacted history.
func TestCut_NotAfterCompaction(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		{{Kind: common.EventTextDelta, TextDelta: "sum"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
		{{Kind: common.EventTextDelta, TextDelta: "partial"}},
	}}
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{onEmit: cancelOnDelta(cancel)}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.5}
	ms := a.State.ModelSettings()
	ms.ContextWindow = 1000
	a.State.SetModelSettings(ms)
	sess.History = compactRunHistory()
	a.markSize(sess, common.Usage{InputTokens: 900})

	a.AddUserMessage(sess, UserInput{Text: "hello"})
	runCancelled(t, ctx, a, sess)

	if n := fe.count(EventCompacted); n != 1 {
		t.Fatalf("EventCompacted count = %d, want 1", n)
	}
	assertNotCut(t, fe, sess, "partial\n\n"+cancelledMarker)
}

// TestCut_ChildWithoutMarkKeepsMarker: a subagent shares the cancel cause but
// its task was not added with AddUserMessage, so it keeps ADR-027.
func TestCut_ChildWithoutMarkKeepsMarker(t *testing.T) {
	client, _ := llmtest.Blocking(t)
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{onEmit: cancelOnDelta(cancel)}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.appendUserMessage(sess, userBlocks("task", nil))

	runCancelled(t, ctx, a, sess)
	assertNotCut(t, fe, sess, "partial\n\n"+cancelledMarker)
}

// TestCut_NextRunStartsFresh: a cut does not stop the next run from being
// cut too, and its message is saved after the cut.
func TestCut_NextRunStartsFresh(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		{{Kind: common.EventTextDelta, TextDelta: "partial"}},
		finalTurn("4"),
	}}
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{onEmit: cancelOnDelta(cancel)}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())

	a.AddUserMessage(sess, UserInput{Text: "first"})
	runCancelled(t, ctx, a, sess)
	assertCut(t, fe, sess, 0, "first")

	a.AddUserMessage(sess, UserInput{Text: "second"})
	if a.mark.cut {
		t.Error("the mark of the cut run is still set")
	}
	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw := sessionFile(t, a, sess)
	if strings.Contains(raw, "first") || strings.Count(raw, "\n") != 2 || !strings.HasPrefix(raw, "{") {
		t.Errorf("session file = %q, want the second message and its reply", raw)
	}
}
