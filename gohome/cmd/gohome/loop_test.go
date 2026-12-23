package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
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

// A cancel for a run that is accepted but has not started cancels that run and
// no other one.
func TestInputLoop_CancelBeforeStart(t *testing.T) {
	client := &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}}
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, client)

	l.loop.cancelRunOrNext() // the loop has not taken the input yet
	fe.input <- agent.UserInput{Text: "first"}
	waitFor(t, "the first run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })
	if n := len(client.Requests()); n != 0 {
		t.Errorf("%d model requests after the cancel, want 0", n)
	}
	if n := fe.count(agent.EventRewound); n != 1 {
		t.Errorf("%d rewound events, want 1", n)
	}

	fe.input <- agent.UserInput{Text: "second"}
	waitFor(t, "the second run to end", func() bool { return fe.count(agent.EventRunDone) == 2 })
	l.stop(t)
	if n := len(client.Requests()); n != 1 {
		t.Errorf("%d model requests, want 1 for the second run", n)
	}
	if n := fe.count(agent.EventRewound); n != 1 {
		t.Errorf("%d rewound events, want no second one", n)
	}
}

// A cancel that comes too late for its run is dropped at the end of that run,
// and so is a second cancel of one run.
func TestInputLoop_LateCancelIsDropped(t *testing.T) {
	client := &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}}
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, client)
	var errs []error
	ended := make(chan struct{}, 1)
	l.loop.onRunEnd = func(err error) {
		if errs = append(errs, err); len(errs) == 1 {
			l.loop.cancelRunOrNext() // the context of the run is gone already
			l.loop.cancelRunOrNext()
			l.loop.dropCancel()
		}
		ended <- struct{}{}
	}
	for range 2 {
		fe.input <- agent.UserInput{Text: "go"}
		<-ended
	}
	l.stop(t)
	if errs[0] != nil || errs[1] != nil {
		t.Errorf("run errors = %v, want none", errs)
	}
	if n := len(client.Requests()); n != 2 {
		t.Errorf("%d model requests, want 2", n)
	}
}

// onRunEnd is called when the session file holds the whole run, and after the
// notice about a failed write.
func TestInputLoop_RunEndAfterTheSessionIsWritten(t *testing.T) {
	fe := &hookFrontend{recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)}}
	l := startLoop(t, fe, &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}})
	notSaved := func() int {
		fe.mu.Lock()
		defer fe.mu.Unlock()
		n := 0
		for _, ev := range fe.events {
			if ev.Kind == agent.EventNotice && strings.HasPrefix(ev.Notice, "session not saved") {
				n++
			}
		}
		return n
	}
	// Work for the background writer, so that it is still busy at the end of the
	// run. bad is an event that it cannot write.
	bad := false
	big := strings.Repeat("x", 1<<20)
	fe.onEmit = func(ev agent.Event) {
		if ev.Kind != agent.EventRunDone {
			return
		}
		for range 10 {
			l.writer.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: big}}})
		}
		if bad {
			l.writer.Emit(42)
		}
	}
	type seen struct {
		size    int64
		notices int
	}
	ends := make(chan seen, 1)
	path := l.path
	l.loop.onRunEnd = func(error) {
		st, err := os.Stat(path)
		if err != nil {
			t.Error(err)
			return
		}
		ends <- seen{st.Size(), notSaved()}
	}

	fe.input <- agent.UserInput{Text: "go"}
	first := <-ends
	if want := l.writer.Len(); first.size != want || first.notices != 0 {
		t.Errorf("at the end of run 1: %d bytes and %d notices, want %d and 0", first.size, first.notices, want)
	}
	bad = true
	fe.input <- agent.UserInput{Text: "go"}
	if second := <-ends; second.notices != 1 {
		t.Errorf("at the end of run 2: %d notices, want 1", second.notices)
	}
	l.stop(t)
}
