package agent

import (
	"context"
	"errors"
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

			if raw := sessionFile(t, a, sess); !strings.Contains(raw, "[Empty reply]") {
				t.Errorf("session file has no empty reply:\n%s", raw)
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

func TestSpawn_EmptyLastReplyIsNotAnOlderText(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{shellCallTurn("Let me look first."), emptyTurn("end_turn")}}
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
