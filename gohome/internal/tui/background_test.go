package tui

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

var (
	bgShellReq    = guard.ApprovalRequest{SessionID: "main", Tool: "shell", Summary: "make"}
	bgConfigReq   = guard.ApprovalRequest{SessionID: "main", Tool: "write", ConfigWrite: true}
	bgSudoReq     = guard.ApprovalRequest{SessionID: "main", Tool: "shell", NeedsSudoPassword: true}
	bgPasswordReq = guard.ApprovalRequest{SessionID: "main", Tool: "shell", NeedsSudoPassword: true, PasswordOnly: true}
)

// detached returns a frontend with no program that was detached with p and
// the sudo password pw.
func detached(p BackgroundPolicy, pw string, queued ...string) *Frontend {
	f := NewFrontend()
	f.Detach(p, inputs(queued...), pw)
	return f
}

func inputs(texts ...string) []agent.UserInput {
	var out []agent.UserInput
	for _, s := range texts {
		out = append(out, agent.UserInput{Text: s})
	}
	return out
}

// wantInput fails unless the next input of f is text.
func wantInput(t *testing.T, f *Frontend, text string) {
	t.Helper()
	in, err := f.AwaitUserInput(context.Background())
	if err != nil || in.Text != text {
		t.Fatalf("AwaitUserInput = %q, %v; want %q", in.Text, err, text)
	}
}

// wantDone fails unless f has no more input.
func wantDone(t *testing.T, f *Frontend) {
	t.Helper()
	if in, err := f.AwaitUserInput(context.Background()); !errors.Is(err, ErrBackgroundDone) {
		t.Fatalf("AwaitUserInput = %q, %v; want ErrBackgroundDone", in.Text, err)
	}
}

// wantDecision fails unless f answers req with outcome and password pw.
func wantDecision(t *testing.T, f *Frontend, req guard.ApprovalRequest, outcome guard.ApprovalOutcome, pw string) guard.ApprovalDecision {
	t.Helper()
	dec, err := f.RequestApproval(context.Background(), req)
	if err != nil || dec.Outcome != outcome || dec.SudoPassword != pw {
		t.Errorf("RequestApproval(%+v) = %+v, %v; want %q with password %q", req, dec, err, outcome, pw)
	}
	return dec
}

func wantParked(t *testing.T, f *Frontend, req guard.ApprovalRequest) {
	t.Helper()
	dec, err := f.RequestApproval(context.Background(), req)
	if !errors.Is(err, tools.ErrParked) || dec != (guard.ApprovalDecision{}) {
		t.Errorf("RequestApproval(%+v) = %+v, %v; want ErrParked", req, dec, err)
	}
}

func TestFrontend_Background(t *testing.T) {
	f := NewFrontend()
	if p, ok := f.Background(); ok || p != "" {
		t.Errorf("before Detach: Background = %q, %v", p, ok)
	}
	if _, err := f.RequestApproval(context.Background(), bgShellReq); err == nil || errors.Is(err, tools.ErrParked) {
		t.Errorf("no program and not detached: err = %v, want the no-program error", err)
	}
	f.Detach(BackgroundAuto, nil, "")
	if p, ok := f.Background(); !ok || p != BackgroundAuto {
		t.Errorf("after Detach: Background = %q, %v", p, ok)
	}
}

func TestFrontend_DetachParkReturnsErrParked(t *testing.T) {
	for _, pw := range []string{"", "pw"} {
		for _, req := range []guard.ApprovalRequest{bgShellReq, bgConfigReq, bgSudoReq} {
			f := detached(BackgroundPark, pw)
			if f.bg.parked {
				t.Error("Parked before any approval")
			}
			wantParked(t, f, req)
			if !f.bg.parked {
				t.Errorf("Parked = false after %+v", req)
			}
		}
	}
}

func TestFrontend_DetachDenyRefuses(t *testing.T) {
	f := detached(BackgroundDeny, "")
	for _, req := range []guard.ApprovalRequest{bgShellReq, bgConfigReq, bgSudoReq} {
		wantDecision(t, f, req, guard.Refuse, "")
	}
	if f.bg.parked {
		t.Error("Parked = true under deny")
	}
}

func TestFrontend_DetachAutoRefusesWithReason(t *testing.T) {
	req := bgShellReq
	req.AutoReason = "deletes files"
	dec := wantDecision(t, detached(BackgroundAuto, ""), req, guard.Refuse, "")
	if !strings.Contains(dec.Message, "(auto): deletes files") {
		t.Errorf("message = %q, want the classifier's reason", dec.Message)
	}
}

func TestFrontend_DetachYoloAllows(t *testing.T) {
	f := detached(BackgroundYolo, "")
	wantDecision(t, f, bgShellReq, guard.AllowOnce, "")
	wantDecision(t, f, bgConfigReq, guard.Refuse, "")
	wantDecision(t, f, bgSudoReq, guard.Refuse, "")
	wantDecision(t, detached(BackgroundYolo, "pw"), bgSudoReq, guard.AllowOnce, "pw")
}

func TestFrontend_DetachPasswordOnly(t *testing.T) {
	for _, p := range []BackgroundPolicy{BackgroundPark, BackgroundDeny, BackgroundAuto, BackgroundYolo} {
		f := detached(p, "pw")
		wantDecision(t, f, bgPasswordReq, guard.AllowOnce, "pw")
		if f.bg.parked {
			t.Errorf("%s: Parked = true after an allowed call", p)
		}
	}
	wantDecision(t, detached(BackgroundDeny, ""), bgPasswordReq, guard.Refuse, "")
	f := detached(BackgroundPark, "")
	wantParked(t, f, bgPasswordReq)
	if !f.bg.parked {
		t.Error("park without a password: Parked = false")
	}
}

func TestFrontend_DetachApprovalCancelled(t *testing.T) {
	f := detached(BackgroundPark, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if dec, err := f.RequestApproval(ctx, bgShellReq); !errors.Is(err, context.Canceled) || dec.Outcome != guard.Deny {
		t.Errorf("RequestApproval = %+v, %v; want Deny, context.Canceled", dec, err)
	}
	if f.bg.parked {
		t.Error("a cancelled call was parked")
	}
}

// TestFrontend_DetachParksPendingApproval checks that a prompt that is open
// on the screen is decided by the policy once Detach runs.
func TestFrontend_DetachParksPendingApproval(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 8)}
	f, _, _ := startSpy(t, spy)
	errc := make(chan error, 1)
	go func() {
		_, err := f.RequestApproval(context.Background(), bgShellReq)
		errc <- err
	}()
	if msg, ok := nextMsg(t, spy.got).(ApprovalReqMsg); !ok {
		t.Fatalf("got %T, want ApprovalReqMsg", msg)
	}
	f.Detach(BackgroundPark, nil, "")
	select {
	case err := <-errc:
		if !errors.Is(err, tools.ErrParked) {
			t.Errorf("err = %v, want ErrParked", err)
		}
	case <-time.After(time.Second):
		t.Fatal("RequestApproval still blocked 1 s after Detach")
	}
}

// TestFrontend_AnswerBeforeDetachWins makes the answer and the detach ready
// at the same time. select picks at random, so it repeats.
func TestFrontend_AnswerBeforeDetachWins(t *testing.T) {
	for range 100 {
		f := detached(BackgroundPark, "")
		reply := make(chan guard.ApprovalDecision, 1)
		reply <- guard.ApprovalDecision{Outcome: guard.AllowOnce}
		dec, err := f.awaitDecision(context.Background(), bgShellReq, reply)
		if err != nil || dec.Outcome != guard.AllowOnce || f.bg.parked {
			t.Fatalf("awaitDecision = %+v, %v, parked %v; want the user's AllowOnce", dec, err, f.bg.parked)
		}
	}
}

// TestFrontend_CancelBeforeDetachIsNotParked is the same for a cancelled run
// whose prompt has no answer.
func TestFrontend_CancelBeforeDetachIsNotParked(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 100 {
		f := detached(BackgroundPark, "")
		if _, err := f.awaitDecision(ctx, bgShellReq, make(chan guard.ApprovalDecision, 1)); !errors.Is(err, context.Canceled) || f.bg.parked {
			t.Fatalf("err = %v, parked %v; want context.Canceled", err, f.bg.parked)
		}
	}
}

func TestFrontend_AwaitUserInputQueuedThenDone(t *testing.T) {
	queued := inputs("one", "two")
	f := NewFrontend()
	f.Detach(BackgroundPark, queued, "")
	queued[0].Text = "changed by the caller"
	wantInput(t, f, "one")
	wantInput(t, f, "two")
	wantDone(t, f)
	wantDone(t, f)
}

// A message the run did not read before it ended comes next, ahead of the
// queued ones: it was typed first.
func TestFrontend_AwaitUserInputSteerThenQueued(t *testing.T) {
	f := detached(BackgroundPark, "", "one", "two")
	f.steer <- "unread"
	wantInput(t, f, "unread")
	wantInput(t, f, "one")
	wantInput(t, f, "two")
	wantDone(t, f)
}

func TestFrontend_AwaitUserInputDoneAfterPark(t *testing.T) {
	f := detached(BackgroundPark, "", "one")
	f.steer <- "unread" // dropped too
	wantParked(t, f, bgShellReq)
	wantDone(t, f)
}

func TestFrontend_AwaitUserInputCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := detached(BackgroundPark, "", "one")
	if in, err := f.AwaitUserInput(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("AwaitUserInput = %q, %v; want context.Canceled", in.Text, err)
	}
	wantParked(t, f, bgShellReq)
	if _, err := f.AwaitUserInput(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("after a park: err = %v, want context.Canceled", err)
	}
}

// TestFrontend_DetachReleasesAwaitUserInput detaches while AwaitUserInput is
// already blocked.
func TestFrontend_DetachReleasesAwaitUserInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		queued []string
		want   string
		err    error
	}{
		{"nothing queued", nil, "", ErrBackgroundDone},
		{"queued", []string{"one"}, "one", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := NewFrontend()
				done := false
				go func() {
					in, err := f.AwaitUserInput(context.Background())
					if in.Text != tc.want || !errors.Is(err, tc.err) {
						t.Errorf("AwaitUserInput = %q, %v; want %q, %v", in.Text, err, tc.want, tc.err)
					}
					done = true
				}()
				synctest.Wait()
				if done {
					t.Fatal("AwaitUserInput returned before Detach")
				}
				f.Detach(BackgroundPark, inputs(tc.queued...), "")
				synctest.Wait()
				if !done {
					t.Fatal("AwaitUserInput still blocked after Detach")
				}
			})
		})
	}
}

// TestFrontend_AwaitUserInputTakesWaitingSender checks that a message the TUI
// is already handing over comes before the queued ones, but not after a
// cancel or a park.
func TestFrontend_AwaitUserInputTakesWaitingSender(t *testing.T) {
	// withSender runs check on a detached frontend with one queued message
	// and a sender blocked on the input channel.
	withSender := func(t *testing.T, check func(t *testing.T, f *Frontend)) {
		synctest.Test(t, func(t *testing.T) {
			f := NewFrontend()
			stop := make(chan struct{})
			go func() {
				select {
				case f.input <- agent.UserInput{Text: "sent"}:
				case <-stop:
				}
			}()
			synctest.Wait()
			f.Detach(BackgroundPark, inputs("queued"), "")
			check(t, f)
			close(stop)
		})
	}
	t.Run("before queued", func(t *testing.T) {
		withSender(t, func(t *testing.T, f *Frontend) {
			wantInput(t, f, "sent")
			wantInput(t, f, "queued")
			wantDone(t, f)
		})
	})
	t.Run("not after park", func(t *testing.T) {
		withSender(t, func(t *testing.T, f *Frontend) {
			wantParked(t, f, bgShellReq)
			wantDone(t, f)
		})
	})
	t.Run("not after cancel", func(t *testing.T) {
		withSender(t, func(t *testing.T, f *Frontend) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			for range 100 {
				if in, err := f.AwaitUserInput(ctx); !errors.Is(err, context.Canceled) {
					t.Fatalf("AwaitUserInput = %q, %v; want context.Canceled", in.Text, err)
				}
			}
		})
	})
}

func TestFrontend_SecondDetachChangesNothing(t *testing.T) {
	f := detached(BackgroundDeny, "pw", "one")
	f.Detach(BackgroundYolo, inputs("two"), "other")
	if p, _ := f.Background(); p != BackgroundDeny {
		t.Errorf("policy = %q, want deny", p)
	}
	wantDecision(t, f, bgShellReq, guard.Refuse, "")
	wantDecision(t, f, bgPasswordReq, guard.AllowOnce, "pw")
	wantInput(t, f, "one")
	wantDone(t, f)
}

func TestFrontend_DetachKeepsWaitingSteer(t *testing.T) {
	f := NewFrontend()
	f.steer <- "turn left"
	f.Detach(BackgroundPark, nil, "")
	select {
	case s := <-f.SteerCh():
		if s != "turn left" {
			t.Errorf("steer = %q", s)
		}
	default:
		t.Error("the waiting steer is gone")
	}
}

// TestFrontend_EmitAfterDetachSendsNothing covers waiting deltas, the flush
// timer and new events.
func TestFrontend_EmitAfterDetachSendsNothing(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 8)}
	f, p, _ := startSpy(t, spy)
	// Set directly, so no real timer can send the delta before Detach.
	f.pending = []AgentEventMsg{{SessionID: "main", Ev: tokenDelta("main", "waiting")}}
	f.flushArmed = true

	f.Detach(BackgroundPark, nil, "")
	if f.pending != nil {
		t.Errorf("pending = %+v, want none", f.pending)
	}
	f.flush() // what the armed timer runs
	f.Emit("main", tokenDelta("main", "late"))
	f.Emit("main", agent.Event{Kind: agent.EventTurnDone})
	f.flush()

	p.Send(AgentEventMsg{SessionID: "last"})
	if msg, ok := nextMsg(t, spy.got).(AgentEventMsg); !ok || msg.SessionID != "last" {
		t.Errorf("the TUI got %+v after Detach", msg)
	}
}

// updateFunc is a tea.Model that calls itself for every message.
type updateFunc func(tea.Msg)

func (u updateFunc) Init() tea.Cmd  { return nil }
func (u updateFunc) View() tea.View { return tea.NewView("") }
func (u updateFunc) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	u(msg)
	return u, nil
}

// TestFrontend_DetachInsideUpdate calls Detach from Update, as the menu does,
// while a flush holds sendMu and waits for that same Update to return. Detach
// must not wait for it, and the flush must drop what it has not sent.
func TestFrontend_DetachInsideUpdate(t *testing.T) {
	f := NewFrontend()
	var mu sync.Mutex
	var got []string
	p := tea.NewProgram(updateFunc(func(msg tea.Msg) {
		ev, ok := msg.(AgentEventMsg)
		if !ok {
			return
		}
		mu.Lock()
		got = append(got, ev.SessionID)
		mu.Unlock()
		if ev.SessionID == "1" {
			f.Detach(BackgroundPark, nil, "")
		}
	}), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	f.SetProgram(p)
	ended := make(chan struct{})
	go func() {
		_, _ = p.Run()
		close(ended)
	}()
	p.Send(spyReady{})
	t.Cleanup(p.Kill)

	for _, id := range []string{"1", "2", "3", "4"} {
		f.pending = append(f.pending, AgentEventMsg{SessionID: id, Ev: tokenDelta(id, "x")})
	}
	flushed := make(chan struct{})
	go func() {
		f.flush()
		p.Send(AgentEventMsg{SessionID: "last"})
		p.Quit()
		close(flushed)
	}()
	for _, ch := range []chan struct{}{flushed, ended} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("Detach inside Update blocked the program")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	// "2" may already be on its way when Detach runs. The later ones are not.
	if slices.Contains(got, "3") || slices.Contains(got, "4") || !slices.Contains(got, "last") {
		t.Errorf("the TUI got %q; want no 3 or 4 after Detach", got)
	}
}

// TestFrontend_DetachWhileInUse runs Detach against every method the agent
// calls. It is meant for -race; each goroutine must also end.
func TestFrontend_DetachWhileInUse(t *testing.T) {
	spy := msgSpy{got: make(chan tea.Msg, 4096)}
	f, _, _ := startSpy(t, spy)
	var wg sync.WaitGroup
	start := make(chan struct{})
	run := func(fn func()) {
		wg.Go(func() {
			<-start
			fn()
		})
	}
	for range 3 {
		run(func() {
			for range 200 {
				f.Emit("main", tokenDelta("main", "a"))
				f.Emit("main", agent.Event{Kind: agent.EventNotice, Notice: "n"})
			}
		})
	}
	run(func() {
		if _, err := f.RequestApproval(context.Background(), bgShellReq); !errors.Is(err, tools.ErrParked) {
			t.Errorf("RequestApproval err = %v, want ErrParked", err)
		}
	})
	run(func() {
		if _, err := f.AwaitUserInput(context.Background()); err != nil && !errors.Is(err, ErrBackgroundDone) {
			t.Errorf("AwaitUserInput err = %v", err)
		}
	})
	run(func() { f.Detach(BackgroundPark, inputs("one"), "") })
	run(func() {
		f.Background()
	})
	close(start)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a call is still blocked after Detach")
	}
}

// A rejected sudo password is not used again: the next call that needs it is
// decided without one. Only the result of a call that got the password counts.
func TestFrontend_BackgroundDropsRejectedPassword(t *testing.T) {
	f := detached(BackgroundPark, "wrong")
	const rejected = "Sorry, try again.\nsudo: 1 incorrect password attempt"
	sudo := func(id string) guard.ApprovalRequest {
		req := bgPasswordReq
		req.ToolUseID = id
		return req
	}
	result := func(id, content string) agent.Event {
		return agent.Event{Kind: agent.EventToolResult, ToolCallID: id, Result: &agent.ToolResult{ToolUseID: id, Content: content}}
	}
	wantDecision(t, f, sudo("t1"), guard.AllowOnce, "wrong")
	f.Emit("main", result("t1", "ok"))
	f.Emit("main", result("t2", rejected)) // another tool, such as read
	wantDecision(t, f, sudo("t3"), guard.AllowOnce, "wrong")
	f.Emit("main", result("t3", rejected))
	wantParked(t, f, sudo("t4"))
}
