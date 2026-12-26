package agent

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type hookTool struct {
	fakeTool
	onRun func()
}

func (h *hookTool) Execute(ctx context.Context, in json.RawMessage) (tools.Result, error) {
	h.onRun()
	return h.fakeTool.Execute(ctx, in)
}

func (p *parkProc) onRun(fn func()) {
	p.a.Tools.Register(&hookTool{fakeTool: fakeTool{name: "fake", content: "ran"}, onRun: fn})
}

func TestResumeParked_ApprovalIsOnDiskBeforeTheToolRuns(t *testing.T) {
	for name, c := range map[string]struct {
		turns [][]common.StreamEvent
		path  func(*parkRig) string
		reply []string
	}{
		"main session": {[][]common.StreamEvent{toolTurn("", "fake:c1")}, func(r *parkRig) string { return r.path }, []string{"done"}},
		"subagent":     {[][]common.StreamEvent{toolTurn("", "subagent:s1"), toolTurn("", "fake:c1")}, (*parkRig).childPath, []string{"child answer", "done"}},
	} {
		t.Run(name, func(t *testing.T) {
			// One thread keeps a queued line queued.
			defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
			r := newParkRig(t)
			r.park(&approver{park: []string{"c1"}}, c.turns...)
			p := r.start(&approver{}, textTurns(c.reply...)...)
			var lines []string
			p.onRun(func() { lines = r.lines(c.path(r)) })
			p.resume(t)
			if countLine(lines, "approval c1") != 1 {
				t.Errorf("file when the tool ran = %q, want the approval", lines)
			}
		})
	}
}

func requireStillWaits(t *testing.T, r *parkRig, p *parkProc, err error, id string) {
	t.Helper()
	if !errors.Is(err, ErrApprovalNotSaved) || errors.Is(err, tools.ErrParked) {
		t.Fatalf("ResumeParked = %v, want ErrApprovalNotSaved", err)
	}
	if ev, ok := p.fe.first(EventError); !ok || !strings.Contains(ev.ErrMessage, "still waits") {
		t.Errorf("error event = %+v", ev)
	}
	if n := p.fe.count(EventToolResult); n != 0 {
		t.Errorf("%d tool results, want 0", n)
	}
	if p.sess.Parked == nil || p.sess.Parked.ToolUseID != id {
		t.Errorf("Parked = %+v, want %s", p.sess.Parked, id)
	}
	if loaded := r.load(r.path); loaded.Parked == nil || loaded.Parked.ToolUseID != id {
		t.Errorf("Parked after a reload = %+v, want %s", loaded.Parked, id)
	}
}

func TestResumeParked_UnsavedApprovalDoesNotRun(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t2"}}, toolTurn("", "fake:t1", "fake:t2", "fake:t3"))
	before := r.load(r.path).History

	p := r.start(&approver{})
	p.onRun(func() { t.Error("the tool ran") })
	r.stop(p)
	requireStillWaits(t, r, p, p.a.ResumeParked(context.Background(), p.sess), "t2")
	if got, want := resultIDs(p.sess.History[len(p.sess.History)-1]), "t1"; len(p.sess.History) != len(before) || got != want {
		t.Errorf("history = %+v, want it as before", p.sess.History)
	}

	if err := p.a.RefuseWhileParked(p.sess, UserInput{Text: "go on"}); err == nil {
		t.Error("RefuseWhileParked = nil, want an error")
	}
	if n := len(p.client.Requests()); n != 0 || len(p.sess.History) != len(before) {
		t.Errorf("%d requests, history %+v; want nothing sent or added", n, p.sess.History)
	}
	if ev, ok := p.fe.first(EventRewound); !ok || ev.RewoundText != "go on" {
		t.Errorf("rewound = %+v, want the text back", ev)
	}

	ap := &approver{}
	p = r.start(ap, textTurns("done")...)
	p.resume(t)
	if strings.Join(ap.asked, ",") != "t2,t3" {
		t.Errorf("asked for %v, want t2, t3", ap.asked)
	}
	checkHistory(t, p.sess.History)
}

func TestResumeParked_CancelWinsOverUnsavedApproval(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1"))
	p := r.start(&approver{})
	p.onRun(func() { t.Error("the tool ran") })
	ctx, cancel := context.WithCancel(context.Background())
	p.fe.approvalFunc = func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		cancel()
		return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
	}
	r.stop(p)
	if err := p.a.ResumeParked(ctx, p.sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("ResumeParked = %v, want Canceled", err)
	}
	checkHistory(t, p.sess.History)
	if p.sess.Parked != nil {
		t.Errorf("Parked = %+v, want nil", p.sess.Parked)
	}
}
