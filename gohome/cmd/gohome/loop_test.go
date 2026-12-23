package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// hookFrontend is a recorderFrontend that calls onEmit after each event.
type hookFrontend struct {
	*recorderFrontend
	onEmit func(agent.Event)
}

func (h *hookFrontend) Emit(id string, ev agent.Event) {
	h.recorderFrontend.Emit(id, ev)
	if h.onEmit != nil {
		h.onEmit(ev)
	}
}

// TestRunLoop_CancelDuringImageAttachCuts checks that a cancel issued while
// the input's images are attached (before Run starts) cancels the run: the
// model is not called, and the user message is removed from the history,
// because nothing ran yet (ADR-029).
func TestRunLoop_CancelDuringImageAttachCuts(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "hi"}, turnEnd("end_turn"),
	}}}
	fe := &hookFrontend{recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)}}
	l := startLoop(t, fe, client)
	l.sess.SetImageDir(filepath.Join(t.TempDir(), "images"))
	src := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, src, 10, 10)
	// EventUserImages is emitted on the loop goroutine right after the
	// images are attached, before Run starts: cancel there, as Esc Esc would.
	fe.onEmit = func(ev agent.Event) {
		if ev.Kind == agent.EventUserImages {
			l.loop.cancelRun()
		}
	}

	fe.input <- agent.UserInput{Text: "see " + src}
	waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })

	if n := fe.count(agent.EventUserImages); n != 1 {
		t.Fatalf("EventUserImages count = %d, want 1", n)
	}
	if n := len(client.Requests()); n != 0 {
		t.Errorf("model called %d times after the cancel, want 0", n)
	}
	l.stop(t)
	if len(l.sess.History) != 0 {
		t.Errorf("history = %+v, want the user message removed", l.sess.History)
	}
	if n := fe.count(agent.EventRewound); n != 1 {
		t.Errorf("EventRewound count = %d, want 1", n)
	}

}

// answerFrontend is a recorderFrontend that answers every approval request
// with dec and err.
type answerFrontend struct {
	*recorderFrontend
	dec guard.ApprovalDecision
	err error
}

func (f *answerFrontend) RequestApproval(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	return f.dec, f.err
}

// parkedHistory is the history of a session parked at call t1.
func parkedHistory() []common.Message {
	return []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "fake", InputJSON: `{}`}}},
	}
}

// TestInputLoop_ResumeParkedInput checks that an input with ResumeParked set
// carries on from the parked call and adds no user message.
func TestInputLoop_ResumeParkedInput(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "done"}, turnEnd("end_turn"),
	}}}
	fe := &answerFrontend{
		recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)},
		dec:              guard.ApprovalDecision{Outcome: guard.AllowOnce},
	}
	l := startLoop(t, fe, client)
	l.sess.History = parkedHistory()
	l.sess.Parked = &session.Parked{ToolUseID: "t1"}

	fe.input <- agent.UserInput{ResumeParked: true}
	waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })
	l.stop(t)

	var roles []common.Role
	for _, m := range l.sess.History {
		roles = append(roles, m.Role)
	}
	want := []common.Role{common.RoleUser, common.RoleAssistant, common.RoleTool, common.RoleAssistant}
	if len(roles) != len(want) {
		t.Fatalf("roles = %v, want %v", roles, want)
	}
	for i := range want {
		if roles[i] != want[i] {
			t.Fatalf("roles = %v, want %v", roles, want)
		}
	}
	if l.sess.Parked != nil {
		t.Errorf("Parked = %+v, want nil", l.sess.Parked)
	}
	if n := len(client.Requests()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

// TestInputLoop_ParkIsNotAFailure checks that a run that parks is not logged
// as failed, and does not count as an error in headless mode.
func TestInputLoop_ParkIsNotAFailure(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	fe := &answerFrontend{
		recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)},
		err:              tools.ErrParked,
	}
	l := startLoop(t, fe, &llmtest.Client{})
	l.sess.History = parkedHistory()
	l.sess.Parked = &session.Parked{ToolUseID: "t1"}
	var runErr error
	l.loop.onRunEnd = func(err error) { runErr = err }

	fe.input <- agent.UserInput{ResumeParked: true}
	waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })
	l.stop(t)

	if !errors.Is(runErr, tools.ErrParked) {
		t.Errorf("run error = %v, want ErrParked", runErr)
	}
	if strings.Contains(logs.String(), "agent run failed") {
		t.Errorf("the park was logged as a failure: %s", logs.String())
	}
}
