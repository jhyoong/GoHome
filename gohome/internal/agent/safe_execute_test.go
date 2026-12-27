package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestRun_PanicTool(t *testing.T) {
	turn1 := toolUseTurn("tc-panic", "panicktool", `{}`)
	turn2 := []common.StreamEvent{
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	fe := &fakeRecorder{}
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, &fakeTool{name: "panicktool", run: func(context.Context) (tools.Result, error) { panic("boom") }})

	mustRun(t, a, sess)

	if res := toolResult(sess.History, "tc-panic"); !res.IsError || res.ResultText != "tool panicked: boom" {
		t.Errorf("result = %+v", res)
	}
	if ev, _ := fe.first(EventToolResult); ev.Result == nil || !ev.Result.IsError || ev.Result.Content != "tool panicked: boom" {
		t.Errorf("tool_result event = %+v", ev)
	}
}

func TestRun_ToolErrorIsErrorResult(t *testing.T) {
	broken := errors.New("disk exploded")
	cases := []struct {
		name string
		res  tools.Result
		want string
	}{
		{"no result", tools.Result{}, "disk exploded"},
		{"success result", tools.Result{Content: "all good"}, "disk exploded"},
		{"own error result", errorResult("write: disk exploded, free some space"), "write: disk exploded, free some space"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &llmtest.Client{Turns: [][]common.StreamEvent{toolTurn("", "broken:t1"), finalTurn("ok")}}
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), &fakeTool{name: "broken", run: func(context.Context) (tools.Result, error) {
				return tc.res, broken
			}})
			a.AddUserMessage(sess, UserInput{Text: "go"})
			mustRun(t, a, sess)
			if got := sess.History[2].Content[0]; !got.IsError || got.ResultText != tc.want {
				t.Errorf("result = %q, IsError %v; want the error %q", got.ResultText, got.IsError, tc.want)
			}
		})
	}
}

func TestSafeExecute_RunEndingErrorsKeepResult(t *testing.T) {
	for _, want := range []error{tools.ErrStopRun, tools.ErrParked, &ParkedError{ToolUseID: "t1"}} {
		res, err := safeExecute("x", func() (tools.Result, error) { return tools.Result{}, want })
		if err != want || res.Content != "" || res.IsError {
			t.Errorf("safeExecute = %+v, %v; want an empty result and %v", res, err, want)
		}
	}
}
