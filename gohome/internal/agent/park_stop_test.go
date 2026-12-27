package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func (r *parkRig) wantParkedAgain(p *parkProc, err error, id string) {
	r.t.Helper()
	if !errors.Is(err, tools.ErrParked) {
		r.t.Errorf("ResumeParked = %v, want ErrParked", err)
	}
	r.stop(p)
	loaded := r.load(r.path)
	if loaded.Parked == nil || loaded.Parked.ToolUseID != id {
		r.t.Errorf("Parked = %+v, want %s", loaded.Parked, id)
	}
	if got := toolResultText(loaded.History, id); got != "" {
		r.t.Errorf("%s result = %q, want none", id, got)
	}
	if n := len(p.client.Requests()); n != 0 {
		r.t.Errorf("%d requests, want 0", n)
	}
}

func TestResumeParked_StopBeforeTheCallStartsParksAgain(t *testing.T) {
	for _, outcome := range []guard.ApprovalOutcome{"", guard.AllowOnce, guard.Deny} {
		r := newParkRig(t)
		r.park(&approver{park: []string{"t2"}}, toolTurn("", "fake:t1", "fake:t2", "fake:t3"))
		p := r.start(&approver{})
		ctx, stop := context.WithCancelCause(context.Background())
		p.fe.approvalFunc = func(ctx context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
			stop(ErrStopAndPark)
			if outcome == "" {
				return guard.ApprovalDecision{}, ctx.Err()
			}
			return guard.ApprovalDecision{Outcome: outcome}, nil
		}
		r.wantParkedAgain(p, p.a.ResumeParked(ctx, p.sess), "t2")
		if n := p.fe.count(EventToolStarted); n != 0 {
			t.Errorf("outcome %q: %d calls started, want none", outcome, n)
		}
	}

	r := newParkRig(t)
	r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1"))
	ap := &approver{}
	p := r.start(ap)
	ctx, stop := context.WithCancelCause(context.Background())
	stop(ErrStopAndPark)
	r.wantParkedAgain(p, p.a.ResumeParked(ctx, p.sess), "t1")
	if len(ap.asked) != 0 {
		t.Errorf("asked for %v after the stop", ap.asked)
	}
}

type runFuncTool struct {
	fakeTool
	run func() tools.Result
}

func (f *runFuncTool) Execute(context.Context, json.RawMessage) (tools.Result, error) {
	return f.run(), nil
}

func TestResumeParked_StopAfterTheCallStartedCancels(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1", "fake:t2"))
	p := r.start(&approver{})
	ctx, stop := context.WithCancelCause(context.Background())
	p.a.Tools.Register(&runFuncTool{fakeTool{name: "fake"}, func() tools.Result {
		stop(ErrStopAndPark)
		return tools.Result{Content: "half done", IsError: true}
	}})
	if err := p.a.ResumeParked(ctx, p.sess); !errors.Is(err, context.Canceled) {
		t.Errorf("ResumeParked = %v, want Canceled", err)
	}
	r.stop(p)
	loaded := r.load(r.path)
	if loaded.Parked != nil {
		t.Errorf("Parked = %+v, want nil: the call ran", loaded.Parked)
	}
	if a, b := toolResultText(loaded.History, "t1"), toolResultText(loaded.History, "t2"); a != "half done" || b != cancelSkipMsg {
		t.Errorf("results = %q, %q", a, b)
	}
}

func TestResumeParked_StopAtAQuestionParksAgain(t *testing.T) {
	r := newParkRig(t)
	p := r.start(&approver{}, toolUseTurn("q1", "question", dbQuestion))
	p.a.Tools.Register(tools.QuestionTool{Asker: &parkAsker{}})
	if err := p.a.Run(context.Background(), p.sess); !errors.Is(err, tools.ErrParked) {
		t.Fatalf("Run = %v, want ErrParked", err)
	}
	r.stop(p)

	p = r.start(&approver{})
	ctx, stop := context.WithCancelCause(context.Background())
	p.a.Tools.Register(tools.QuestionTool{Asker: stoppedAsker(func() { stop(ErrStopAndPark) })})
	r.wantParkedAgain(p, p.a.ResumeParked(ctx, p.sess), "q1")
}

type stoppedAsker func()

func (s stoppedAsker) AskUser(ctx context.Context, _ tools.QuestionRequest) ([]tools.Answer, error) {
	s()
	return nil, ctx.Err()
}

func TestResumeParked_StopParksTheSubagentAgain(t *testing.T) {
	for _, early := range []bool{true, false} {
		r := newParkRig(t)
		r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("", "fake:c1"))
		p := r.start(&approver{})
		ctx, stop := context.WithCancelCause(context.Background())
		p.fe.approvalFunc = func(ctx context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
			stop(ErrStopAndPark)
			return guard.ApprovalDecision{}, ctx.Err()
		}
		if early {
			stop(ErrStopAndPark)
		}
		r.wantParkedAgain(p, p.a.ResumeParked(ctx, p.sess), "s1")
		if child := r.load(r.childPath()).Parked; child == nil || child.ToolUseID != "c1" {
			t.Errorf("early %v: subagent Parked = %+v, want c1", early, child)
		}

		p = r.start(&approver{}, textTurns("child answer", "parent answer")...)
		p.resume(t)
		checkHistory(t, p.sess.History)
		if got := lastTextIn(p.sess.History); got != "parent answer" {
			t.Errorf("early %v: last reply = %q", early, got)
		}
	}
}
