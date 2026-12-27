package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func textMsg(role common.Role, text string) common.Message {
	return common.Message{Role: role, Content: []common.Block{{Kind: common.BlockText, Text: text}}}
}

func chat(texts ...string) []common.Message {
	msgs := make([]common.Message, len(texts))
	for i, text := range texts {
		role := common.RoleUser
		if i%2 == 1 {
			role = common.RoleAssistant
		}
		msgs[i] = textMsg(role, text)
	}
	return msgs
}

func longRunHistory() []common.Message {
	h := compactRunHistory()
	for i := range h[:len(h)-1] {
		h[i].Content[0].Text = strings.Repeat("w", 40)
	}
	return h
}

func TestEstimateTokens(t *testing.T) {
	a, sess, _ := newTestAgent(t, &llmtest.Client{}, &fakeRecorder{})
	a.Prompt.Identity = strings.Repeat("s", 40)
	a.Prompt.Env = ""
	sess.History = []common.Message{textMsg(common.RoleUser, strings.Repeat("u", 400))}

	if got := a.estimateTokens(sess); got != 110 {
		t.Errorf("no mark: got %d, want 110", got)
	}

	a.markSize(sess, common.Usage{InputTokens: 500, CacheReadTokens: 100, OutputTokens: 50})
	sess.History = append(sess.History, common.Message{Role: common.RoleTool, Content: []common.Block{
		{Kind: common.BlockToolResult, ResultText: strings.Repeat("r", 800)},
	}})
	if got := a.estimateTokens(sess); got != 650+320 {
		t.Errorf("mark: got %d, want 970", got)
	}

	a.sizeMark.sessionID = "other"
	if got := a.estimateTokens(sess); got != (40+400)/4+320 {
		t.Errorf("other session's mark: got %d, want %d", got, (40+400)/4+320)
	}

	a.markSize(sess, common.Usage{InputTokens: 5000})
	sess.History = sess.History[:1]
	if got := a.estimateTokens(sess); got != 110 {
		t.Errorf("shorter history: got %d, want 110", got)
	}
}

func TestRun_PreTurnCompactsAfterLargeToolResult(t *testing.T) {
	toolTurn := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "big", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use", Usage: &common.Usage{InputTokens: 100}},
	}
	summary := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	reply := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: &common.Usage{InputTokens: 200}},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn, summary, reply}}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "big", content: strings.Repeat("x", 4000)})
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)
	a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.25}
	ms := a.State.ModelSettings()
	ms.ContextWindow = 2000
	a.State.SetModelSettings(ms)
	sess.History = longRunHistory()

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(client.Requests()) != 3 {
		t.Fatalf("Stream calls = %d, want 3 (turn, compaction, turn)", len(client.Requests()))
	}
	var kinds []EventKind
	for _, ev := range fe.events {
		if ev.Kind == EventCompacting || ev.Kind == EventCompacted {
			kinds = append(kinds, ev.Kind)
		}
	}
	if len(kinds) != 2 || kinds[0] != EventCompacting || kinds[1] != EventCompacted {
		t.Errorf("compaction events = %v, want [compacting compacted]", kinds)
	}
	if a.sizeMark.tokens != 200 || a.sizeMark.histLen != len(sess.History) {
		t.Errorf("sizeMark = %+v, want 200 tokens at history length %d", a.sizeMark, len(sess.History))
	}
}

func TestCompactNow(t *testing.T) {
	summary := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "summary"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}

	t.Run("compacts below the threshold and ignores the wait", func(t *testing.T) {
		client := &llmtest.Client{Turns: [][]common.StreamEvent{summary}}
		fe := &fakeRecorder{}
		a, sess, _ := newTestAgent(t, client, fe)
		sess.History = longRunHistory()
		a.compactWait = compactWait{sessionID: sess.ID, minLen: 1000}

		if err := a.CompactNow(context.Background(), sess); err != nil {
			t.Fatalf("CompactNow: %v", err)
		}
		if len(client.Requests()) != 1 {
			t.Errorf("Stream calls = %d, want 1", len(client.Requests()))
		}
		last := fe.events[len(fe.events)-1]
		if last.Kind != EventRunDone {
			t.Errorf("last event = %s, want run_done", last.Kind)
		}
		if fe.count(EventCompacted) == 0 {
			t.Error("no compacted event")
		}
	})

	t.Run("too short gives a notice", func(t *testing.T) {
		client := &llmtest.Client{}
		fe := &fakeRecorder{}
		a, sess, _ := newTestAgent(t, client, fe)
		sess.History = []common.Message{textMsg(common.RoleUser, "hi")}

		if err := a.CompactNow(context.Background(), sess); err != nil {
			t.Fatalf("CompactNow: %v", err)
		}
		if len(client.Requests()) != 0 {
			t.Errorf("Stream calls = %d, want 0", len(client.Requests()))
		}
		if n := noticeWith(fe, "Nothing to compact"); n != 1 {
			t.Errorf("Nothing to compact notices = %d, want 1", n)
		}
	})

	t.Run("failure gives a notice", func(t *testing.T) {
		failed := []common.StreamEvent{{Kind: common.EventError, Err: errString("server said no")}}
		client := &llmtest.Client{Turns: [][]common.StreamEvent{failed}}
		fe := &fakeRecorder{}
		a, sess, _ := newTestAgent(t, client, fe)
		sess.History = compactRunHistory()

		if err := a.CompactNow(context.Background(), sess); err != nil {
			t.Fatalf("CompactNow: %v", err)
		}
		if n := noticeWith(fe, "Compaction failed: server said no"); n != 1 {
			t.Errorf("failure notices = %d, want 1", n)
		}
	})
}

type errString string

func (e errString) Error() string { return string(e) }

func noticeWith(fe *fakeRecorder, text string) int {
	n := 0
	for _, ev := range fe.events {
		if ev.Kind == EventNotice && strings.Contains(ev.Notice, text) {
			n++
		}
	}
	return n
}

func TestRun_ReplyWithoutInputCountsKeepsMark(t *testing.T) {
	const whole = -1
	counted := &common.Usage{InputTokens: 100}
	added := 160_000 + len("done")/4
	cases := []struct {
		name          string
		first, second *common.Usage
		want          int
	}{
		{"input", counted, &common.Usage{InputTokens: 70, OutputTokens: 5}, 75},
		{"cache read only", counted, &common.Usage{CacheReadTokens: 70}, 70},
		{"cache write only", counted, &common.Usage{CacheWriteTokens: 70}, 70},
		{"all zero after a real count", counted, &common.Usage{}, 100 + added},
		{"output only after a real count", counted, &common.Usage{OutputTokens: 5}, 100 + added},
		{"no usage after a real count", counted, nil, 100 + added},
		{"zeros in every reply", &common.Usage{}, &common.Usage{}, whole},
		{"output only in every reply", &common.Usage{OutputTokens: 5}, &common.Usage{OutputTokens: 5}, whole},
		{"no usage in any reply", nil, nil, whole},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{
				{
					{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "big", InputJSON: `{}`},
					{Kind: common.EventTurnDone, StopReason: "tool_use", Usage: tc.first},
				},
				{
					{Kind: common.EventTextDelta, TextDelta: "done"},
					{Kind: common.EventTurnDone, StopReason: "end_turn", Usage: tc.second},
				},
			}}
			reg := tools.NewRegistry()
			reg.Register(&fakeTool{name: "big", content: strings.Repeat("x", 400_000)})
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), reg)
			a.AddUserMessage(sess, UserInput{Text: "go"})
			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}

			want := tc.want
			if want == whole {
				want = len(a.Prompt.Text())/4 + messageTokens(sess.History...)
			}
			if got := a.estimateTokens(sess); got != want {
				t.Errorf("estimate = %d, want %d", got, want)
			}
		})
	}
}

func TestRetryEventSaysWhatIsRetried(t *testing.T) {
	reply := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "text"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{reply, reply}}
	fe := &fakeRecorder{}
	a, sess, _ := newTestAgent(t, client, fe)
	sess.History = longRunHistory()
	if err := a.CompactNow(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	for i, compacting := range []bool{true, false} {
		fe.events = nil
		client.Requests()[i].OnRetry(common.RetryInfo{Retry: 1})
		if ev, ok := fe.first(EventRetrying); !ok || ev.RetryCompact != compacting {
			t.Errorf("request %d: event %+v, want RetryCompact %v", i, ev, compacting)
		}
	}
}
