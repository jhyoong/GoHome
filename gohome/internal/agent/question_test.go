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

type stopAsker struct{}

func (stopAsker) AskUser(context.Context, tools.QuestionRequest) ([]tools.Answer, error) {
	return nil, tools.ErrStopRun
}

const dbQuestion = `{"questions":[{"label":"DB","question":"Which database?"}]}`

func TestRun_QuestionStopEndsRun(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventToolCallDone, ToolCallID: "q1", ToolName: "question", InputJSON: dbQuestion},
		{Kind: common.EventToolCallDone, ToolCallID: "t2", ToolName: "later", InputJSON: `{}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}}}
	later := &fakeTool{name: "later"}
	fe := &fakeRecorder{}
	a, sess := newTestAgentWithGuard(t, client, fe, compileYoloGuard(t), tools.QuestionTool{Asker: stopAsker{}}, later)

	err := a.Run(context.Background(), sess)
	var de *DeniedError
	if !errors.As(err, &de) || de.Tool != "question" || de.Summary != "Which database?" {
		t.Fatalf("Run: got %v, want a DeniedError for the question", err)
	}
	if later.runs != 0 {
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

func TestSpawnQuestionStopEndsOnlyChild(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{toolUseTurn("q1", "question", dbQuestion)}}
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

type parkAsker struct{}

func (parkAsker) AskUser(context.Context, tools.QuestionRequest) ([]tools.Answer, error) {
	return nil, tools.ErrParked
}

type askerFunc func() []tools.Answer

func (f askerFunc) AskUser(context.Context, tools.QuestionRequest) ([]tools.Answer, error) {
	return f(), nil
}

func TestQuestion_ParksAndIsAskedAgain(t *testing.T) {
	for name, c := range map[string]struct {
		turns    [][]common.StreamEvent
		path     func(*parkRig) string
		id, want string
	}{
		"main session": {[][]common.StreamEvent{toolUseTurn("q1", "question", dbQuestion)}, func(r *parkRig) string { return r.path }, "q1", "DB: SQLite"},
		"subagent":     {[][]common.StreamEvent{toolTurn("", "subagent:s1"), toolUseTurn("q1", "question", dbQuestion)}, (*parkRig).childPath, "s1", "child done"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newParkRig(t)
			p := r.start(&approver{}, c.turns...)
			p.a.Tools.Register(tools.QuestionTool{Asker: parkAsker{}})
			if err := p.a.Run(context.Background(), p.sess); !errors.Is(err, tools.ErrParked) {
				t.Fatalf("Run = %v, want ErrParked", err)
			}
			r.stop(p)
			if lines := r.lines(c.path(r)); countLine(lines, "parked q1") != 1 || countLine(lines, "tool_result q1") != 0 {
				t.Fatalf("lines = %q, want the question parked with no result", lines)
			}

			p = r.start(&approver{}, finalTurn("child done"), finalTurn("done"))
			asked := false
			p.a.Tools.Register(tools.QuestionTool{Asker: askerFunc(func() []tools.Answer {
				asked = true
				p.a.State.Writer().Len()
				for _, path := range []string{r.path, c.path(r)} {
					if r.load(path).Parked == nil {
						t.Errorf("%s is not parked while the question is open", path)
					}
				}
				return []tools.Answer{{Text: "SQLite"}}
			})})
			p.resume(t)
			r.stop(p)
			if !asked || r.load(r.path).Parked != nil || r.load(c.path(r)).Parked != nil {
				t.Errorf("asked = %v, want the question asked and the park cleared by its answer", asked)
			}
			if got := toolResultText(p.sess.History, c.id); !strings.HasPrefix(got, c.want) {
				t.Errorf("result = %q, want %q", got, c.want)
			}
			checkHistory(t, p.sess.History)
		})
	}
}
