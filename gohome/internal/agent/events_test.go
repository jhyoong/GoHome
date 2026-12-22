package agent

import (
	"context"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

// Compile-time check: Frontend interface is satisfied by fakeFrontend.
var _ Frontend = (*fakeRecorder)(nil)

// fakeRecorder is the shared test double used across all agent tests.
type fakeRecorder struct {
	events       []Event
	approval     guard.ApprovalDecision
	approvalFunc func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error)
	steerCh      chan string
	// onEmit, when set, is called with each event after it is recorded.
	onEmit func(Event)
}

// count returns how many recorded events have the given kind.
func (f *fakeRecorder) count(kind EventKind) int {
	n := 0
	for _, ev := range f.events {
		if ev.Kind == kind {
			n++
		}
	}
	return n
}

// first returns the first recorded event of the given kind.
func (f *fakeRecorder) first(kind EventKind) (Event, bool) {
	for _, ev := range f.events {
		if ev.Kind == kind {
			return ev, true
		}
	}
	return Event{}, false
}

// notices returns the text of every recorded EventNotice.
func (f *fakeRecorder) notices() []string {
	var out []string
	for _, ev := range f.events {
		if ev.Kind == EventNotice {
			out = append(out, ev.Notice)
		}
	}
	return out
}

func (f *fakeRecorder) Emit(_ string, ev Event) {
	f.events = append(f.events, ev)
	if f.onEmit != nil {
		f.onEmit(ev)
	}
}

func (f *fakeRecorder) RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	if f.approvalFunc != nil {
		return f.approvalFunc(ctx, req)
	}
	return f.approval, nil
}

func (f *fakeRecorder) AwaitUserInput(_ context.Context) (UserInput, error) {
	return UserInput{}, nil
}

func (f *fakeRecorder) SteerCh() <-chan string {
	if f.steerCh == nil {
		return nil
	}
	return f.steerCh
}

// TestEventKindConstants verifies the string values for each EventKind.
func TestEventKindConstants(t *testing.T) {
	cases := []struct {
		kind EventKind
		want string
	}{
		{EventTokenDelta, "token_delta"},
		{EventToolCallDone, "tool_call_done"},
		{EventToolResult, "tool_result"},
		{EventUsageUpdated, "usage_updated"},
		{EventTurnDone, "turn_done"},
		{EventSessionStarted, "session_started"},
		{EventSessionEnded, "session_ended"},
		{EventError, "error"},
		{EventThinkingDelta, "thinking_delta"},
		{EventThinkingDone, "thinking_done"},
		{EventToolDenied, "tool_denied"},
		{EventRunDone, "run_done"},
		{EventSessionSwapped, "session_swapped"},
		{EventSending, "sending"},
		{EventCompacted, "compacted"},
		{EventRewound, "rewound"},
	}
	for _, tc := range cases {
		if string(tc.kind) != tc.want {
			t.Errorf("EventKind %v: got %q, want %q", tc.kind, string(tc.kind), tc.want)
		}
	}
}
