package agent

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func emptyTurn(stopReason string) []common.StreamEvent {
	return []common.StreamEvent{{Kind: common.EventTurnDone, StopReason: stopReason}}
}

func TestRun_EmptyReplyIsRecorded(t *testing.T) {
	cases := []struct {
		name       string
		stopReason string
		notice     string
	}{
		{"normal end", "end_turn", emptyReplyNotice},
		{"token limit", "max_tokens", common.TokenLimitNotice("max_tokens")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{emptyTurn(tc.stopReason), finalTurn("answer")}}
			fe := &fakeRecorder{}
			a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
			a.State.Writer().Emit(sess.StartEvent())

			a.AddUserMessage(sess, UserInput{Text: "one"})
			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := fe.notices(); !slices.Equal(got, []string{tc.notice}) {
				t.Errorf("notices = %q, want only %q", got, tc.notice)
			}

			a.AddUserMessage(sess, UserInput{Text: "two"})
			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("second Run: %v", err)
			}
			var sent []string
			for _, msg := range client.Last().Messages {
				sent = append(sent, string(msg.Role)+" "+lastTextOf(msg))
			}
			if want := []string{"user one", "assistant [Empty reply]", "user two"}; !slices.Equal(sent, want) {
				t.Errorf("second request = %q, want %q", sent, want)
			}

			sessionFile(t, a, sess)
			loaded, err := session.Load(filepath.Join(sess.CWD(), "session.jsonl"))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !reflect.DeepEqual(loaded.History, sess.History) {
				t.Errorf("loaded history = %+v, want %+v", loaded.History, sess.History)
			}
		})
	}
}

func TestRun_EmptyReplyThenSteer(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{emptyTurn("end_turn"), finalTurn("answer")}}
	fe := &fakeRecorder{steerCh: make(chan string, 1)}
	fe.steerCh <- "steer text"
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
	a.AddUserMessage(sess, UserInput{Text: "one"})

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var texts []string
	for _, msg := range sess.History {
		texts = append(texts, lastTextOf(msg))
	}
	if want := []string{"one", "[Empty reply]", "steer text", "answer"}; !slices.Equal(texts, want) {
		t.Errorf("history = %q, want %q", texts, want)
	}
}

type textlessReply struct {
	name   string
	events []common.StreamEvent
	stored []common.Block
}

func textlessReplies() []textlessReply {
	blank := common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "\n\n"}
	think := common.StreamEvent{Kind: common.EventThinkingDelta, ThinkingDelta: "hmm"}
	signed := common.StreamEvent{Kind: common.EventThinkingDone, Signature: "sig"}
	end := emptyTurn("end_turn")[0]
	blankBlock := common.Block{Kind: common.BlockText, Text: "\n\n"}
	thinkBlock := common.Block{Kind: common.BlockThinking, Text: "hmm", Signature: "sig"}
	return []textlessReply{
		{"no blocks", []common.StreamEvent{end}, []common.Block{{Kind: common.BlockText, Text: "[Empty reply]"}}},
		{"white space", []common.StreamEvent{blank, end}, []common.Block{blankBlock}},
		{"thinking then white space", []common.StreamEvent{think, signed, blank, end}, []common.Block{thinkBlock, blankBlock}},
		{"only thinking", []common.StreamEvent{think, signed, end}, []common.Block{thinkBlock}},
		{"only a signature", []common.StreamEvent{signed, end}, []common.Block{{Kind: common.BlockThinking, Signature: "sig"}}},
	}
}

func TestRun_TextlessReplyShowsNotice(t *testing.T) {
	for _, tc := range textlessReplies() {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{tc.events}}
			fe := &fakeRecorder{}
			a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.NewRegistry())
			a.AddUserMessage(sess, UserInput{Text: "one"})

			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := fe.notices(); !slices.Equal(got, []string{emptyReplyNotice}) {
				t.Errorf("notices = %q, want only %q", got, emptyReplyNotice)
			}
			if got := sess.History[len(sess.History)-1].Content; !reflect.DeepEqual(got, tc.stored) {
				t.Errorf("stored blocks = %+v, want %+v", got, tc.stored)
			}
		})
	}
}

func TestSpawn_TextlessLastReplyIsNotAnOlderText(t *testing.T) {
	for _, tc := range textlessReplies() {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{shellCallTurn("Let me look first."), tc.events}}
			fe := &fakeRecorder{}
			a := spawnAgentWith(t, client, fe, compileYoloGuard(t))

			text, isError, err := a.Spawn(context.Background(), "task", "", "")
			if err != nil || isError {
				t.Fatalf("Spawn: err=%v isError=%v", err, isError)
			}
			if !strings.HasPrefix(text, "(no text reply)\n\n[subagent parent-sub-1.") {
				t.Errorf("text = %q, want (no text reply)", text)
			}
			if ev, _ := fe.first(EventNotice); ev.SessionID != "parent-sub-1" || ev.Notice != emptyReplyNotice {
				t.Errorf("notice = %+v, want the empty reply notice of the subagent", ev)
			}
		})
	}
}

func TestRun_ToolCallWithoutTextShowsNoNotice(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", "fake:t1"), toolTurn("\n\n", "fake:t2"), finalTurn("ok")}}
	fe := &fakeRecorder{}
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "fake", content: "ran"})
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := fe.notices(); len(got) != 0 {
		t.Errorf("notices = %q, want none", got)
	}
}

func TestResumeParked_BlankReplyOfChildIsNone(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("\n\n", "fake:c1"))

	p := r.start(&approver{deny: []string{"c1"}}, textTurns("parent answer")...)
	p.resume(t)
	if got := toolResultText(p.sess.History, "s1"); !strings.Contains(got, "Last reply from the subagent:\n(none)\n") {
		t.Errorf("s1 result = %q, want last reply (none)", got)
	}
}

func TestSpawnResume_CompactThenFailQuotesNoOldReply(t *testing.T) {
	long := strings.Repeat("old answer two ", 40)
	client := &llmtest.Client{Turns: textTurns("old answer one", long, "old answer three", "old answer four", "summary")}
	a := spawnAgentWith(t, client, &fakeRecorder{}, compileYoloGuard(t))
	resumeID := ""
	for range 4 {
		if _, _, err := a.Spawn(context.Background(), "task", "", resumeID); err != nil {
			t.Fatalf("Spawn: %v", err)
		}
		resumeID = "parent-sub-1"
	}

	client.Err = errors.New("boom")
	a.CompactCfg = CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.01}
	a.State.SetModelSettings(ModelSettings{Name: "model", ConfigName: "anthropic", ContextWindow: 100})
	text, isError, err := a.Spawn(context.Background(), "more", "", resumeID)
	if err != nil || !isError {
		t.Fatalf("resume: err=%v isError=%v text=%q", err, isError, text)
	}
	child, _, err := a.loadChild(a.State.Session(), resumeID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(child.History, func(m common.Message) bool {
		return strings.HasPrefix(lastTextOf(m), session.CompactSummaryPrefix)
	}) {
		t.Fatalf("the child did not compact: %+v", child.History)
	}
	if !strings.Contains(text, "Last reply from the subagent:\n(none)\n") {
		t.Errorf("text = %q, want last reply (none)", text)
	}
}
