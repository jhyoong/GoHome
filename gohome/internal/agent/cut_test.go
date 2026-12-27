package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func userCancelCtx(t *testing.T) (context.Context, func()) {
	t.Helper()
	ctx, cancel := context.WithCancelCause(context.Background())
	t.Cleanup(func() { cancel(nil) })
	return ctx, func() { cancel(ErrUserCancel) }
}

func cancelOnDelta(cancel func()) func(Event) {
	return func(ev Event) {
		if ev.Kind == EventTokenDelta {
			cancel()
		}
	}
}

func runCancelled(t *testing.T, ctx context.Context, a *Agent, sess *session.Session) {
	t.Helper()
	if err := a.Run(ctx, sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: got %v, want context.Canceled", err)
	}
}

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

func assertNotCut(t *testing.T, fe *fakeRecorder, sess *session.Session, marker string) {
	t.Helper()
	if n := fe.count(EventRewound); n != 0 {
		t.Errorf("EventRewound count = %d, want 0", n)
	}
	assertCancelMarker(t, sess.History, marker)
}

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

func TestCut_ChildWithoutMarkKeepsMarker(t *testing.T) {
	client, _ := llmtest.Blocking(t)
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{onEmit: cancelOnDelta(cancel)}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.appendUserMessage(sess, userBlocks("task", nil))

	runCancelled(t, ctx, a, sess)
	assertNotCut(t, fe, sess, "partial\n\n"+cancelledMarker)
}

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

func TestCut_KeepsModelSwitch(t *testing.T) {
	start := ModelSettings{Name: "model", ConfigName: "anthropic"}
	other := ModelSettings{Name: "new", ConfigName: "new-cfg"}
	sameName := ModelSettings{Name: "model", ConfigName: "new-cfg"}
	cases := []struct {
		name     string
		before   []ModelSettings
		during   []ModelSettings
		want     ModelSettings
		wantRecs int
	}{
		{"no switch", nil, nil, start, 0},
		{"switch during the run", nil, []ModelSettings{other}, other, 1},
		{"switch to another config of the same model", nil, []ModelSettings{sameName}, sameName, 1},
		{"switch and back", nil, []ModelSettings{other, start}, start, 0},
		{"switch before the run", []ModelSettings{other}, nil, other, 1},
		{"back to the first model during the run", []ModelSettings{other}, []ModelSettings{start}, start, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := llmtest.Blocking(t)
			fe := &fakeRecorder{}
			a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
			a.save(session.SessionStart{ID: sess.ID, CWD: sess.CWD(), Model: start.Name, ModelConfig: start.ConfigName, StartedAt: time.Now()})
			for _, ms := range tc.before {
				a.State.SetModelSettings(ms)
			}

			for i, during := range [][]ModelSettings{tc.during, nil} {
				ctx, cancel := userCancelCtx(t)
				fe.events = nil
				fe.onEmit = func(ev Event) {
					if ev.Kind == EventTokenDelta {
						for _, ms := range during {
							a.State.SetClientAndModel(client, ms)
						}
						cancel()
					}
				}
				a.AddUserMessage(sess, UserInput{Text: "hello"})
				runCancelled(t, ctx, a, sess)
				assertCut(t, fe, sess, 0, "hello")
				if t.Failed() {
					t.Fatalf("cancel %d failed", i+1)
				}
			}

			raw := sessionFile(t, a, sess)
			if n := strings.Count(raw, `"type":"model_change"`); n != tc.wantRecs || strings.Contains(raw, "hello") {
				t.Errorf("model_change records = %d, want %d and no message:\n%s", n, tc.wantRecs, raw)
			}
			loaded, err := session.Load(filepath.Join(sess.CWD(), "session.jsonl"))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if loaded.Model != tc.want.Name || loaded.ModelConfig != tc.want.ConfigName {
				t.Errorf("loaded model = %s/%s, want %s/%s", loaded.Model, loaded.ModelConfig, tc.want.Name, tc.want.ConfigName)
			}
		})
	}
}

type steerHookFrontend struct {
	*fakeRecorder
	onSteerCheck func()
}

func (f steerHookFrontend) SteerCh() <-chan string {
	f.onSteerCheck()
	return f.fakeRecorder.SteerCh()
}

func TestCut_NotAfterTheRunIsFinished(t *testing.T) {
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{finalTurn("answer")}}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.Frontend = steerHookFrontend{fe, cancel}

	a.AddUserMessage(sess, UserInput{Text: "hello"})
	if err := a.Run(ctx, sess); err != nil {
		t.Fatalf("Run = %v, want nil: the cancel came too late", err)
	}
	if n := fe.count(EventRewound); n != 0 || len(sess.History) != 2 {
		t.Errorf("%d rewound events, history %+v; want the finished run kept", n, sess.History)
	}
}

func TestCut_NotAfterADenyEndedTheRun(t *testing.T) {
	ctx, cancel := userCancelCtx(t)
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.Deny}}
	fe.onEmit = func(ev Event) {
		if ev.Kind == EventToolDenied {
			cancel()
		}
	}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "write"})
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", "write:t1")}}
	a, sess := newTestAgentWithGuard(t, client, fe, askGuard(t, fe), reg)

	a.AddUserMessage(sess, UserInput{Text: "hello"})
	if err := a.Run(ctx, sess); !errors.Is(err, ErrToolDenied) {
		t.Fatalf("Run = %v, want the deny: the cancel came too late", err)
	}
	if n := fe.count(EventRewound); n != 0 || len(sess.History) != 3 {
		t.Errorf("%d rewound events, history %+v; want the denied run kept", n, sess.History)
	}
}
