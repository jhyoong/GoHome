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

// parkAsker parks the first question and answers the later ones.
type parkAsker struct{ asked int }

func (p *parkAsker) AskUser(context.Context, tools.QuestionRequest) ([]tools.Answer, error) {
	p.asked++
	if p.asked == 1 {
		return nil, tools.ErrParked
	}
	return []tools.Answer{{Text: "SQLite"}}, nil
}

// TestQuestion_ParksAndIsAskedAgain checks that a run parks at a question that
// nobody can answer, and that the next process asks it again and carries on.
func TestQuestion_ParksAndIsAskedAgain(t *testing.T) {
	r := newParkRig(t)
	asker := &parkAsker{}
	p := r.start(&approver{}, toolUseTurn("q1", "question", dbQuestion))
	p.a.Tools.Register(tools.QuestionTool{Asker: asker})
	if err := p.a.Run(context.Background(), p.sess); !errors.Is(err, tools.ErrParked) {
		t.Fatalf("Run = %v, want ErrParked", err)
	}
	r.stop(p)
	lines := r.lines(r.path)
	if countLine(lines, "parked q1") != 1 || countLine(lines, "tool_result q1") != 0 {
		t.Fatalf("lines = %q, want the question parked with no result", lines)
	}

	p = r.start(&approver{}, finalTurn("done"))
	p.a.Tools.Register(tools.QuestionTool{Asker: asker})
	if p.sess.Parked == nil || p.sess.Parked.ToolUseID != "q1" {
		t.Fatalf("Parked = %+v, want q1", p.sess.Parked)
	}
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatal(err)
	}
	if got := toolResultText(p.sess.History, "q1"); got != "DB: SQLite" || asker.asked != 2 {
		t.Errorf("result = %q after %d questions, want the answer", got, asker.asked)
	}
	checkHistory(t, p.sess.History)
	r.stop(p)
}

// TestQuestion_ChildParksParent is the same for a subagent's question.
func TestQuestion_ChildParksParent(t *testing.T) {
	r := newParkRig(t)
	asker := &parkAsker{}
	p := r.start(&approver{}, toolTurn("", "subagent:s1"), toolUseTurn("q1", "question", dbQuestion))
	p.a.Tools.Register(tools.QuestionTool{Asker: asker})
	if err := p.a.Run(context.Background(), p.sess); !errors.Is(err, tools.ErrParked) {
		t.Fatalf("Run = %v, want ErrParked", err)
	}
	r.stop(p)
	if lines := r.lines(r.childPath()); countLine(lines, "parked q1") != 1 {
		t.Fatalf("child lines = %q, want the question parked", lines)
	}

	p = r.start(&approver{}, finalTurn("child done"), finalTurn("done"))
	p.a.Tools.Register(tools.QuestionTool{Asker: asker})
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatal(err)
	}
	if got := toolResultText(p.sess.History, "s1"); !strings.Contains(got, "child done") || asker.asked != 2 {
		t.Errorf("result = %q after %d questions, want the child's reply", got, asker.asked)
	}
	r.stop(p)
}
