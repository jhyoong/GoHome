package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// stopAsker is a user who dismisses every question.
type stopAsker struct{}

func (stopAsker) AskUser(context.Context, tools.QuestionRequest) ([]tools.Answer, error) {
	return nil, tools.ErrStopRun
}

const dbQuestion = `{"questions":[{"label":"DB","question":"Which database?"}]}`

// TestRun_QuestionStopEndsRun checks that dismissing a question ends the run
// like a deny and stop: the later call of the message is skipped.
func TestRun_QuestionStopEndsRun(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventToolCallDone, ToolCallID: "q1", ToolName: "question", InputJSON: dbQuestion},
		{Kind: common.EventToolCallDone, ToolCallID: "t2", ToolName: "later", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}}}
	executedLater := false
	reg := tools.NewRegistry()
	reg.Register(tools.QuestionTool{Asker: stopAsker{}})
	reg.Register(&trackingTool{fakeTool: &fakeTool{name: "later"}, executed: &executedLater})
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), reg)

	err := a.Run(context.Background(), sess)
	var de *DeniedError
	if !errors.As(err, &de) || de.Tool != "question" || de.Summary != "Which database?" {
		t.Fatalf("Run: got %v, want a DeniedError for the question", err)
	}
	if executedLater {
		t.Error("the later call ran")
	}
	results := sess.History[len(sess.History)-1].Content
	if len(results) != 2 || results[0].ResultText != "The user dismissed the questions and stopped the run." || results[1].ResultText != denySkipMsg {
		t.Errorf("results = %+v", results)
	}
	if fe.count(EventToolDenied) != 1 {
		t.Error("no tool_denied event")
	}
}

// TestSpawnQuestionStopEndsOnlyChild checks that dismissing a subagent's
// question stops the child, and the parent hears which question it was.
func TestSpawnQuestionStopEndsOnlyChild(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventToolCallDone, ToolCallID: "q1", ToolName: "question", InputJSON: dbQuestion},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}}}
	a := spawnAgentWith(t, client, &fakeRecorder{}, compileYoloGuard(t))
	a.Tools.Register(tools.QuestionTool{Asker: stopAsker{}})

	text, isError, err := a.Spawn(context.Background(), "task", "", "")
	if err != nil || isError {
		t.Fatalf("Spawn: isError = %v, err = %v; want a normal result", isError, err)
	}
	if !strings.Contains(text, `was stopped: the user denied question "Which database?".`) {
		t.Errorf("text = %q", text)
	}
}
