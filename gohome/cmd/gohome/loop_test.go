package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/image/imagetest"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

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

func TestRunLoop_CancelDuringImageAttachCuts(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{{
		{Kind: common.EventTextDelta, TextDelta: "hi"}, turnEnd("end_turn"),
	}}}
	fe := &hookFrontend{recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)}}
	l := startLoop(t, fe, client)
	l.sess.SetImageDir(filepath.Join(t.TempDir(), "images"))
	src := filepath.Join(t.TempDir(), "a.png")
	imagetest.WritePNG(t, src, 10, 10)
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

type answerFrontend struct {
	*recorderFrontend
	dec guard.ApprovalDecision
	err error
}

func (f *answerFrontend) RequestApproval(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	return f.dec, f.err
}

func parkedHistory() []common.Message {
	return []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "shell", InputJSON: `{}`}}},
	}
}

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

func TestInputLoop_CancelIsNotAFailure(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, blockingClient(t))
	fe.input <- agent.UserInput{Text: "go"}
	waitFor(t, "the first event", func() bool { return fe.total() > 0 })
	l.loop.cancelRun()
	waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })
	l.stop(t)

	if strings.Contains(logs.String(), "agent run failed") {
		t.Errorf("the cancel was logged as a failure: %s", logs.String())
	}
}

func TestInputLoop_UnsavedApprovalKeepsTheCallWaiting(t *testing.T) {
	client := &llmtest.Client{}
	fe := &answerFrontend{
		recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)},
		dec:              guard.ApprovalDecision{Outcome: guard.AllowOnce},
	}
	l := startLoop(t, fe, client)
	l.sess.History = parkedHistory()
	l.sess.Parked = &session.Parked{ToolUseID: "t1"}
	var ends []string
	l.loop.onRunEnd = func(err error) {
		outcome, text := runOutcome(err)
		ends = append(ends, outcome+": "+text)
	}
	if err := l.writer.Close(); err != nil {
		t.Fatal(err)
	}

	for i, in := range []agent.UserInput{{ResumeParked: true}, {Text: "go on"}, {Compact: true}} {
		fe.input <- in
		waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == i+1 })
	}
	l.stop(t)

	want := []string{"error: the approval could not be saved", "error: not sent: a tool call still waits", "error: not sent: a tool call still waits"}
	if len(ends) != len(want) {
		t.Fatalf("run ends = %q, want %d", ends, len(want))
	}
	for i := range want {
		if !strings.HasPrefix(ends[i], want[i]) {
			t.Errorf("run end %d = %q, want %q", i, ends[i], want[i])
		}
	}
	if n := fe.count(agent.EventRewound); n != 1 {
		t.Errorf("%d rewound events, want 1 for the message", n)
	}
	if n := len(client.Requests()); n != 0 || len(l.sess.History) != 2 {
		t.Errorf("%d requests, %d messages; want none sent and none added", n, len(l.sess.History))
	}
	if got := endReason(l.state, "user_quit"); got != "parked" {
		t.Errorf("end reason = %q, want parked", got)
	}
}

func TestInputLoop_CancelBeforeStart(t *testing.T) {
	client := &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}}
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, client)

	l.loop.cancelRunOrNext()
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
			l.loop.cancelRunOrNext()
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

func cancelledInput(in agent.UserInput) agent.UserInput {
	in.Cancel = new(atomic.Bool)
	in.Cancel.Store(true)
	return in
}

func TestInputLoop_CancelledInputDoesNotRun(t *testing.T) {
	client := &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}}
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, client)

	fe.input <- cancelledInput(agent.UserInput{Text: "first"})
	waitFor(t, "the first run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })
	if n := len(client.Requests()); n != 0 {
		t.Errorf("%d model requests for a cancelled input, want 0", n)
	}
	if n := fe.count(agent.EventRewound); n != 1 {
		t.Errorf("%d rewound events, want 1", n)
	}

	fe.input <- agent.UserInput{Text: "second", Cancel: new(atomic.Bool)}
	waitFor(t, "the second run to end", func() bool { return fe.count(agent.EventRunDone) == 2 })
	l.stop(t)
	if n := len(client.Requests()); n != 1 {
		t.Errorf("%d model requests, want 1 for the second input", n)
	}
}

func TestInputLoop_CancelledParkedInput(t *testing.T) {
	fe := &answerFrontend{
		recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)},
		dec:              guard.ApprovalDecision{Outcome: guard.AllowOnce},
	}
	client := &llmtest.Client{}
	l := startLoop(t, fe, client)
	l.sess.History = parkedHistory()
	l.sess.Parked = &session.Parked{ToolUseID: "t1"}

	fe.input <- cancelledInput(agent.UserInput{ResumeParked: true})
	waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })
	l.stop(t)
	if n := fe.count(agent.EventToolStarted); n != 0 || len(client.Requests()) != 0 {
		t.Errorf("%d tools started, %d requests; want none", n, len(client.Requests()))
	}
	if l.sess.Parked != nil {
		t.Errorf("Parked = %+v, want nil", l.sess.Parked)
	}
}

func TestInputLoop_ForeignWriteIsANotice(t *testing.T) {
	fe := &hookFrontend{recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)}}
	l := startLoop(t, fe, blockingClient(t))
	fe.onEmit = func(ev agent.Event) {
		if ev.Kind != agent.EventTokenDelta {
			return
		}
		f, err := os.OpenFile(l.path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Error(err)
			return
		}
		_, err = f.WriteString("theirs\n")
		if err := errors.Join(err, f.Close()); err != nil {
			t.Error(err)
		}
		l.loop.cancelRun()
	}
	notices := make(chan string, 1)
	l.loop.onRunEnd = func(error) {
		fe.mu.Lock()
		defer fe.mu.Unlock()
		text := ""
		for _, ev := range fe.events {
			if ev.Kind == agent.EventNotice {
				text += ev.Notice
			}
		}
		notices <- text
	}

	fe.input <- agent.UserInput{Text: "mine"}
	got := <-notices
	if !strings.HasPrefix(got, "session not saved: ") || !strings.Contains(got, "another process") {
		t.Errorf("notices = %q, want the foreign write", got)
	}
	l.stop(t)
	raw, err := os.ReadFile(l.path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "theirs") || !strings.Contains(string(raw), "mine") {
		t.Errorf("file = %q, want both lines kept", raw)
	}
}

func TestInputLoop_NoSwapWhileTheMessageIsAdded(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.png")
	if err := os.WriteFile(bad, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	fe := &hookFrontend{recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)}}
	l := startLoop(t, fe, newTurnEndClient())
	target := swapTarget(t, "swapped")
	swapErr := make(chan error, 1)
	fe.onEmit = func(ev agent.Event) {
		if ev.Kind == agent.EventNotice && strings.Contains(ev.Notice, "Could not attach image") {
			swapErr <- l.state.Swap(target)
		}
	}
	fe.input <- agent.UserInput{Text: "see " + bad}
	if err := <-swapErr; !errors.Is(err, agent.ErrRunActive) {
		t.Errorf("Swap while the message is added = %v, want ErrRunActive", err)
	}
	waitFor(t, "the run to end", func() bool { return fe.count(agent.EventRunDone) == 1 })
	if err := l.state.Swap(target); err != nil {
		t.Errorf("Swap after the run: %v", err)
	}
	t.Cleanup(func() { _ = l.state.Writer().Close() })
	l.stop(t)
}

func TestInputLoop_IdleAfterEveryInput(t *testing.T) {
	for name, in := range map[string]agent.UserInput{
		"message while a call waits":    {Text: "go on"},
		"compaction while a call waits": {Compact: true},
		"resume without a parked call":  {ResumeParked: true},
	} {
		t.Run(name, func(t *testing.T) {
			fe := &hookFrontend{recorderFrontend: &recorderFrontend{input: make(chan agent.UserInput, 1)}}
			l := startLoop(t, fe, newTurnEndClient())
			if !in.ResumeParked {
				l.sess.Parked = &session.Parked{ToolUseID: "t1"}
			}
			target := swapTarget(t, "swapped")
			swapErr := make(chan error, 1)
			fe.onEmit = func(ev agent.Event) {
				if ev.Kind == agent.EventRunDone {
					swapErr <- l.state.Swap(target)
				}
			}
			fe.input <- in
			if err := <-swapErr; err != nil {
				t.Errorf("Swap at run_done = %v, want nil", err)
			}
			t.Cleanup(func() { _ = l.state.Writer().Close() })
			l.stop(t)
		})
	}
}
