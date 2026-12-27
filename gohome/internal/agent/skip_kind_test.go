package agent

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func eventSkip(events []Event, id string) common.SkipKind {
	for _, ev := range events {
		if ev.Kind == EventToolResult && ev.ToolCallID == id && ev.Result != nil {
			return ev.Result.Skip
		}
	}
	return "no result"
}

func TestSkipKindReachesEventsAndTheSessionFile(t *testing.T) {
	turn := func(input string) []common.StreamEvent {
		return []common.StreamEvent{
			{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "fake", InputJSON: `{}`},
			{Kind: common.EventToolCallDone, ToolCallID: "tc2", ToolName: "fake", InputJSON: input},
			{Kind: common.EventTurnDone, StopReason: "tool_use"},
		}
	}
	for _, c := range []struct {
		name, steer, input string
		deny, cancel       bool
		want               [2]common.SkipKind
	}{
		{"steer", "do X", `{}`, false, false, [2]common.SkipKind{"", common.SkipSteered}},
		{"cancel", "", `{}`, false, true, [2]common.SkipKind{"", common.SkipCancelled}},
		{"deny", "", `{}`, true, false, [2]common.SkipKind{common.SkipDenied, common.SkipAfterDenied}},
		{"bad input", "", `{`, false, false, [2]common.SkipKind{"", ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{turn(c.input), finalTurn("ok")}}
			fe := &fakeRecorder{steerCh: make(chan string, 1), approval: guard.ApprovalDecision{Outcome: guard.Deny}}
			if c.steer != "" {
				fe.steerCh <- c.steer
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fe.onEmit = func(ev Event) {
				if c.cancel && ev.Kind == EventToolStarted {
					cancel()
				}
			}
			reg := tools.NewRegistry()
			reg.Register(&fakeTool{name: "fake", content: "ok"})
			g := compileYoloGuard(t)
			if c.deny {
				g = askGuard(t, fe)
			}
			a, sess := newTestAgentWithGuard(t, client, fe, g, reg)
			a.save(session.SessionStart{ID: sess.ID, CWD: sess.CWD(), StartedAt: time.Now()})
			a.appendUserMessage(sess, userBlocks("go", nil))
			_ = a.Run(ctx, sess)
			if err := a.State.Writer().Close(); err != nil {
				t.Fatal(err)
			}
			loaded, err := session.Load(filepath.Join(sess.CWD(), "session.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			for i, id := range []string{"tc1", "tc2"} {
				if got := eventSkip(fe.events, id); got != c.want[i] {
					t.Errorf("%s event: skip = %q, want %q", id, got, c.want[i])
				}
				if got := loaded.History[2].Content[i].Skip; got != c.want[i] {
					t.Errorf("%s in the file: skip = %q, want %q", id, got, c.want[i])
				}
			}
		})
	}
}
