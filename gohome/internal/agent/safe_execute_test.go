package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func TestRun_PanicTool(t *testing.T) {
	turn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc-panic", ToolName: "panicktool", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	turn2 := []common.StreamEvent{
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{turn1, turn2}}

	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "panicktool", panics: true})

	fe := &fakeRecorder{}
	g := compileYoloGuard(t)
	a, sess := newTestAgentWithGuard(t, client, fe, g, reg)

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("Run: %v", err)
	}

	var foundPanicResult bool
	for _, msg := range sess.History {
		if msg.Role == common.RoleTool {
			for _, b := range msg.Content {
				if b.IsError && strings.Contains(b.ResultText, "tool panicked") {
					foundPanicResult = true
				}
			}
		}
	}
	if !foundPanicResult {
		t.Errorf("expected an IsError block containing 'tool panicked' in history")
	}

	var sawErrResult bool
	for _, ev := range fe.events {
		if ev.Kind == EventToolResult && ev.Result != nil && ev.Result.IsError &&
			strings.Contains(ev.Result.Content, "tool panicked") {
			sawErrResult = true
		}
	}
	if !sawErrResult {
		t.Errorf("frontend did not receive IsError EventToolResult for panicking tool")
	}
}

type errTool struct {
	fakeTool
	res tools.Result
	err error
}

func (e *errTool) Execute(context.Context, json.RawMessage) (tools.Result, error) {
	return e.res, e.err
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
			reg := tools.NewRegistry()
			reg.Register(&errTool{fakeTool: fakeTool{name: "broken"}, res: tc.res, err: broken})
			a, sess := newTestAgentWithGuard(t, client, &fakeRecorder{}, compileYoloGuard(t), reg)
			a.AddUserMessage(sess, UserInput{Text: "go"})
			if err := a.Run(context.Background(), sess); err != nil {
				t.Fatalf("Run: %v", err)
			}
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
