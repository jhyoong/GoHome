package tui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func TestModelInARealProgram(t *testing.T) {
	fe := NewFrontend()
	var out strings.Builder
	p := tea.NewProgram(New(fe, ""), tea.WithInput(nil), tea.WithOutput(&out), tea.WithWindowSize(80, 24), tea.WithoutSignals())
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()

	reply := make(chan guard.ApprovalDecision, 1)
	p.Send(ApprovalReqOn(guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls")}, reply))
	p.Send(tuitest.Text("1"))
	select {
	case dec := <-reply:
		if dec.Outcome != guard.AllowOnce {
			t.Errorf("outcome = %q", dec.Outcome)
		}
	case <-time.After(5 * time.Second):
		t.Error("no answer to the approval")
	}

	p.Send(tuitest.Text("fix it"))
	p.Send(enterKey)
	select {
	case in := <-fe.input:
		if in.Text != "fix it" {
			t.Errorf("input = %q", in.Text)
		}
	case <-time.After(5 * time.Second):
		t.Error("nothing was sent")
	}

	p.Quit()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "fix it") {
		t.Errorf("the message was not drawn:\n%q", out.String())
	}
}

func TestSendSteerAndQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := sentRun(t)
		requireView(t, m, "Sending ·", "> do the task")
		submit(m, "steer msg")
		requireView(t, m, "Message pending: the model reads it after the current step")
		submit(m, "fix the tests")
		requireView(t, m, "Queued:", "fix the tests")

		<-m.steerCh
		sendEv(m, "main", agent.Event{Kind: agent.EventSteerDelivered, SteerText: "steer msg"})
		if got := sentInputs(m, runDone(m)); len(got) != 1 || got[0].Text != "fix the tests" {
			t.Errorf("inputs = %+v, want the queued message", got)
		}
	})
}
