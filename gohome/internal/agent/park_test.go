package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// --- helpers ----------------------------------------------------------------

// approver is an approvalFunc that parks the calls in park, denies the calls
// in deny and allows the rest. asked lists the tool_use IDs it was asked for.
type approver struct {
	park, deny []string
	asked      []string
}

func (p *approver) approve(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	p.asked = append(p.asked, req.ToolUseID)
	switch {
	case slices.Contains(p.park, req.ToolUseID):
		return guard.ApprovalDecision{}, guard.ErrParked
	case slices.Contains(p.deny, req.ToolUseID):
		return guard.ApprovalDecision{Outcome: guard.Deny}, nil
	}
	return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
}

// toolTurn is a model turn with text (when not empty) and one tool call per
// "<tool>:<tool_use ID>" in calls.
func toolTurn(text string, calls ...string) []common.StreamEvent {
	var evs []common.StreamEvent
	if text != "" {
		evs = append(evs, common.StreamEvent{Kind: common.EventTextDelta, TextDelta: text})
	}
	for _, c := range calls {
		name, id, _ := strings.Cut(c, ":")
		evs = append(evs, common.StreamEvent{Kind: common.EventToolCallDone, ToolCallID: id, ToolName: name, InputJSON: `{"task":"child task"}`})
	}
	return append(evs, common.StreamEvent{Kind: common.EventTurnDone, StopReason: "tool_use"})
}

// parkRig is a saved session that agents of several gohome processes work on,
// one after the other.
type parkRig struct {
	t    *testing.T
	home string
	path string // the session file
}

// parkProc is one gohome process on the session of a parkRig.
type parkProc struct {
	a      *Agent
	sess   *session.Session
	fe     *fakeRecorder
	client *llmtest.Client
}

// newParkRig returns a rig whose session file holds the user message "go".
func newParkRig(t *testing.T) *parkRig {
	t.Helper()
	home := t.TempDir()
	sess, path := session.Create(home, "parent", home, "model", "anthropic")
	r := &parkRig{t: t, home: home, path: path}
	w := sessiontest.OpenWriter(t, path)
	w.Emit(sess.StartEvent())
	w.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "go"}}})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return r
}

// start loads the session file into a new agent. The model answers with turns.
func (r *parkRig) start(ap *approver, turns ...[]common.StreamEvent) *parkProc {
	r.t.Helper()
	sess := r.load(r.path)
	fe := &fakeRecorder{approvalFunc: ap.approve}
	client := &llmtest.Client{Turns: turns, Err: errors.New("no more turns")}
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    askGuard(r.t, fe),
		Frontend: fe,
		State:    NewSessionState(sess, sessiontest.OpenWriter(r.t, r.path), client),
		Prompt:   sysprompt.Prompt{Identity: "system"},
		Home:     r.home,
	}
	a.Tools.Register(&fakeTool{name: "fake", content: "ran"})
	a.Tools.Register(tools.NewSubagentTool(a))
	return &parkProc{a: a, sess: sess, fe: fe, client: client}
}

// stop closes the session file, as the end of the process does.
func (r *parkRig) stop(p *parkProc) {
	r.t.Helper()
	if err := p.a.State.Writer().Close(); err != nil {
		r.t.Fatal(err)
	}
}

func (r *parkRig) load(path string) *session.Session {
	r.t.Helper()
	sess, err := session.Load(path)
	if err != nil {
		r.t.Fatal(err)
	}
	return sess
}

// childPath returns the file of the only subagent.
func (r *parkRig) childPath() string {
	r.t.Helper()
	ls, err := session.ListChildren(r.home, r.home, "parent")
	if err != nil || len(ls) != 1 {
		r.t.Fatalf("children = %v, err %v, want one", ls, err)
	}
	return ls[0].Path
}

// park runs turns until the run parks, and ends the process.
func (r *parkRig) park(ap *approver, turns ...[]common.StreamEvent) *parkProc {
	r.t.Helper()
	p := r.start(ap, turns...)
	if err := p.a.Run(context.Background(), p.sess); !errors.Is(err, guard.ErrParked) {
		r.t.Fatalf("Run = %v, want ErrParked", err)
	}
	r.stop(p)
	return p
}

// lines returns "<type> <ID>" for every line of a session file that names a
// tool call, a child or an end reason, and "<type>" for the others.
func (r *parkRig) lines(path string) []string {
	r.t.Helper()
	var out []string
	for _, m := range readJSONLLines(r.t, path) {
		s := jsonString(m, "type")
		for _, key := range []string{"toolUseId", "childId", "reason"} {
			if v := jsonString(m, key); v != "" {
				s += " " + v
			}
		}
		out = append(out, s)
	}
	return out
}

func countLine(lines []string, want string) int {
	n := 0
	for _, l := range lines {
		if l == want {
			n++
		}
	}
	return n
}

// resultIDs returns the tool_use IDs of the results in msg, in order.
func resultIDs(msg common.Message) string {
	var ids []string
	for _, b := range msg.Content {
		ids = append(ids, b.ToolUseID)
	}
	return strings.Join(ids, ",")
}

// checkHistory fails unless every assistant message with tool calls is
// followed by one RoleTool message with its results in order.
func checkHistory(t *testing.T, hist []common.Message) {
	t.Helper()
	for i, msg := range hist {
		calls := toolCalls(hist[:i+1])
		if len(calls) == 0 {
			if msg.Role == common.RoleTool && (i == 0 || len(toolCalls(hist[:i])) == 0) {
				t.Errorf("message %d holds results of no call", i)
			}
			continue
		}
		var want []string
		for _, c := range calls {
			want = append(want, c.ToolUseID)
		}
		if i+1 >= len(hist) || hist[i+1].Role != common.RoleTool {
			t.Errorf("calls %v have no results", want)
			continue
		}
		if got := resultIDs(hist[i+1]); got != strings.Join(want, ",") {
			t.Errorf("results = %s, want %v", got, want)
		}
	}
}

// --- main session -----------------------------------------------------------

func TestRun_ParkStopsWithoutResults(t *testing.T) {
	r := newParkRig(t)
	p := r.park(&approver{park: []string{"t2"}}, toolTurn("", "fake:t1", "fake:t2"))

	lines := r.lines(r.path)
	for want, n := range map[string]int{"tool_result t1": 1, "parked t2": 1, "tool_result t2": 0, "assistant_message": 1} {
		if got := countLine(lines, want); got != n {
			t.Errorf("%d %q lines, want %d: %q", got, want, n, lines)
		}
	}
	if raw, _ := os.ReadFile(r.path); strings.Contains(string(raw), cancelledMarker) {
		t.Error("the file has a cancel marker")
	}
	if n := len(p.client.Requests()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
	if p.sess.Parked == nil || p.sess.Parked.ToolUseID != "t2" {
		t.Errorf("Parked = %+v, want t2", p.sess.Parked)
	}
	if got := resultIDs(p.sess.History[len(p.sess.History)-1]); got != "t1" {
		t.Errorf("results in the history = %s, want t1", got)
	}
	if n := p.fe.count(EventRunDone); n != 1 {
		t.Errorf("%d run_done events, want 1", n)
	}
	if n := p.fe.count(EventError); n != 0 {
		t.Errorf("%d error events, want 0", n)
	}
}

func TestResumeParked_RunsParkedCallThenContinues(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t2"}}, toolTurn("", "fake:t1", "fake:t2"))

	ap := &approver{}
	p := r.start(ap, textTurns("all done")...)
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("ResumeParked: %v", err)
	}
	if !slices.Equal(ap.asked, []string{"t2"}) {
		t.Errorf("asked for %v, want t2 only", ap.asked)
	}
	h := p.sess.History
	if len(h) != 4 || resultIDs(h[2]) != "t1,t2" || lastTextIn(h) != "all done" {
		t.Fatalf("history = %+v", h)
	}
	reqs := p.client.Requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests, want 1", len(reqs))
	}
	if last := reqs[0].Messages[len(reqs[0].Messages)-1]; last.Role != common.RoleTool || resultIDs(last) != "t1,t2" {
		t.Errorf("last message of the request = %+v", last)
	}
	if p.sess.Parked != nil {
		t.Errorf("Parked = %+v, want nil", p.sess.Parked)
	}
}

// TestResumeParked_MiddleCall parks t2 of three calls: the saved result of t1
// is kept, t2 and t3 run, and the file loads back with a valid history.
func TestResumeParked_MiddleCall(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t2"}}, toolTurn("", "fake:t1", "fake:t2", "fake:t3"))

	ap := &approver{}
	p := r.start(ap, textTurns("all done")...)
	p.a.Tools.Register(&fakeTool{name: "fake", content: "ran again"})
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("ResumeParked: %v", err)
	}
	r.stop(p)
	if !slices.Equal(ap.asked, []string{"t2", "t3"}) {
		t.Errorf("asked for %v, want t2, t3", ap.asked)
	}
	loaded := r.load(r.path)
	if loaded.Parked != nil {
		t.Errorf("loaded Parked = %+v, want nil", loaded.Parked)
	}
	for name, h := range map[string][]common.Message{"live": p.sess.History, "loaded": loaded.History} {
		checkHistory(t, h)
		if len(h) != 4 || len(h[2].Content) != 3 {
			t.Fatalf("%s history = %+v", name, h)
		}
		for i, want := range []string{"ran", "ran again", "ran again"} {
			if got := h[2].Content[i].ResultText; got != want {
				t.Errorf("%s result %d = %q, want %q", name, i, got, want)
			}
		}
	}
}

// TestResumeParked_InvalidInputStaysInvalid parks before a call whose input
// was cut off. After a load from the file the call is still not offered for
// approval and does not run.
func TestResumeParked_InvalidInputStaysInvalid(t *testing.T) {
	r := newParkRig(t)
	turn := toolTurn("", "fake:t1", "fake:t2")
	turn[1].InputJSON = `{"path": "a.g`
	r.park(&approver{park: []string{"t1"}}, turn)

	ap := &approver{}
	p := r.start(ap, textTurns("ok")...)
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("ResumeParked: %v", err)
	}
	if !slices.Equal(ap.asked, []string{"t1"}) {
		t.Errorf("asked for %v, want t1 only", ap.asked)
	}
	if got := toolResultText(p.sess.History, "t1"); got != "ran" {
		t.Errorf("t1 result = %q, want ran", got)
	}
	if got := toolResultText(p.sess.History, "t2"); got != invalidToolInputMsg {
		t.Errorf("t2 result = %q, want %q", got, invalidToolInputMsg)
	}
}

func TestResumeParked_DenyStopSkipsRest(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1", "fake:t2"))

	p := r.start(&approver{deny: []string{"t1"}})
	err := p.a.ResumeParked(context.Background(), p.sess)
	var de *DeniedError
	if !errors.As(err, &de) {
		t.Fatalf("ResumeParked = %v, want a DeniedError", err)
	}
	checkHistory(t, p.sess.History)
	if got := p.sess.History[2].Content[1].ResultText; got != denySkipMsg {
		t.Errorf("t2 result = %q, want %q", got, denySkipMsg)
	}
	if n := len(p.client.Requests()); n != 0 {
		t.Errorf("%d requests, want 0", n)
	}
}

func TestResumeParked_ParksAgain(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1", "fake:t2"))

	p := r.start(&approver{park: []string{"t2"}})
	if err := p.a.ResumeParked(context.Background(), p.sess); !errors.Is(err, guard.ErrParked) {
		t.Fatalf("ResumeParked = %v, want ErrParked", err)
	}
	r.stop(p)
	loaded := r.load(r.path)
	if loaded.Parked == nil || loaded.Parked.ToolUseID != "t2" {
		t.Fatalf("Parked = %+v, want t2", loaded.Parked)
	}
	if got := resultIDs(loaded.History[len(loaded.History)-1]); got != "t1" {
		t.Errorf("saved results = %s, want t1", got)
	}
}

func TestResumeParked_NoParkedIsError(t *testing.T) {
	r := newParkRig(t)
	p := r.start(&approver{})
	if err := p.a.ResumeParked(context.Background(), p.sess); err == nil {
		t.Error("ResumeParked = nil, want an error")
	}
	if n := len(p.client.Requests()); n != 0 {
		t.Errorf("%d requests, want 0", n)
	}
	// A frontend that started the run must see it end.
	if n := p.fe.count(EventRunDone); n != 1 {
		t.Errorf("%d run_done events, want 1", n)
	}
}

func TestResumeParked_CancelledBeforeStart(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1", "fake:t2"))

	ap := &approver{}
	p := r.start(ap)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.a.ResumeParked(ctx, p.sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("ResumeParked = %v, want Canceled", err)
	}
	checkHistory(t, p.sess.History)
	for _, b := range p.sess.History[2].Content {
		if b.ResultText != "skipped: cancelled" {
			t.Errorf("%s result = %q", b.ToolUseID, b.ResultText)
		}
	}
	if p.sess.Parked != nil || len(ap.asked) != 0 {
		t.Errorf("Parked = %+v, asked for %v, want none", p.sess.Parked, ap.asked)
	}
}

// TestResumeParked_UserCancelIsRecorded cancels at the re-shown prompt, with a
// mark left by an earlier run. The run is recorded as cancelled (ADR-027), not
// cut from the history (ADR-029).
func TestResumeParked_UserCancelIsRecorded(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t1"}}, toolTurn("", "fake:t1"))

	p := r.start(&approver{})
	p.a.mark = runMark{set: true, fileLen: -1, text: "earlier"}
	ctx, cancel := context.WithCancelCause(context.Background())
	p.fe.approvalFunc = func(ctx context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		cancel(ErrUserCancel)
		return guard.ApprovalDecision{}, ctx.Err()
	}
	if err := p.a.ResumeParked(ctx, p.sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("ResumeParked = %v, want Canceled", err)
	}
	if n := p.fe.count(EventRewound); n != 0 {
		t.Error("the run was cut from the history")
	}
	checkHistory(t, p.sess.History)
	if got := lastTextIn(p.sess.History); got != cancelledMarker {
		t.Errorf("last reply = %q, want %q", got, cancelledMarker)
	}
}

// TestRun_CancelWinsOverPark cancels the run while the call parks: the run is
// recorded as cancelled, with a result for every call.
func TestRun_CancelWinsOverPark(t *testing.T) {
	r := newParkRig(t)
	p := r.start(&approver{}, toolTurn("", "fake:t1", "fake:t2"))
	ctx, cancel := context.WithCancel(context.Background())
	p.fe.approvalFunc = func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		cancel()
		return guard.ApprovalDecision{}, guard.ErrParked
	}
	if err := p.a.Run(ctx, p.sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v, want Canceled", err)
	}
	r.stop(p)
	checkHistory(t, p.sess.History)
	if loaded := r.load(r.path); p.sess.Parked != nil || loaded.Parked != nil {
		t.Errorf("Parked = %+v, loaded %+v, want nil", p.sess.Parked, loaded.Parked)
	}
}

// TestResumeParked_SteerWaitsForFirstCall sends a steer before the resume: the
// parked call still runs, and the steer skips the next one.
func TestResumeParked_SteerWaitsForFirstCall(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"t2"}}, toolTurn("", "fake:t1", "fake:t2", "fake:t3"))

	p := r.start(&approver{}, textTurns("ok")...)
	p.fe.steerCh = make(chan string, 1)
	p.fe.steerCh <- "do this instead"
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("ResumeParked: %v", err)
	}
	res := p.sess.History[2].Content
	if res[1].ResultText != "ran" || res[2].ResultText != steerSkipMsg {
		t.Errorf("results = %q, %q", res[1].ResultText, res[2].ResultText)
	}
}

// --- subagents --------------------------------------------------------------

func TestSpawn_ChildParkParksParent(t *testing.T) {
	r := newParkRig(t)
	p := r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("looking", "fake:c1"))

	parent := r.lines(r.path)
	if countLine(parent, "parked s1 parent-sub-1") != 1 || countLine(parent, "subagent_done parent-sub-1") != 0 ||
		countLine(parent, "tool_result s1") != 0 {
		t.Errorf("parent file = %q", parent)
	}
	child := r.lines(r.childPath())
	if countLine(child, "parked c1") != 1 || countLine(child, "session_end parked") != 1 {
		t.Errorf("child file = %q", child)
	}
	if ev, ok := p.fe.first(EventSessionEnded); !ok || ev.EndReason != "parked" {
		t.Errorf("session_ended = %+v, want reason parked", ev)
	}
	loaded := r.load(r.path)
	if want := (session.Parked{ToolUseID: "s1", ChildID: "parent-sub-1"}); loaded.Parked == nil || *loaded.Parked != want {
		t.Errorf("loaded Parked = %+v, want %+v", loaded.Parked, want)
	}
}

func TestResumeParked_ChildThenParent(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1", "fake:t2"), toolTurn("looking", "fake:c1"))

	ap := &approver{}
	p := r.start(ap, textTurns("child answer", "parent answer")...)
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("ResumeParked: %v", err)
	}
	r.stop(p)
	// The subagent call was allowed before the park.
	if !slices.Equal(ap.asked, []string{"c1", "t2"}) {
		t.Errorf("asked for %v, want c1, t2", ap.asked)
	}
	checkHistory(t, p.sess.History)
	res := p.sess.History[2].Content[0]
	if res.IsError || !strings.HasPrefix(res.ResultText, "child answer") || !strings.Contains(res.ResultText, `resume_id="parent-sub-1"`) {
		t.Errorf("s1 result = %+v", res)
	}
	if got := lastTextIn(p.sess.History); got != "parent answer" {
		t.Errorf("last reply = %q", got)
	}
	if n := len(p.client.Requests()); n != 2 {
		t.Errorf("%d requests, want 2", n)
	}
	if ev, _ := p.fe.first(EventSessionStarted); ev.ToolCallID != "s1" || ev.ParentSessionID != "parent" {
		t.Errorf("session_started = %+v", ev)
	}

	parent, child := r.lines(r.path), r.lines(r.childPath())
	if countLine(parent, "subagent_spawn parent-sub-1") != 1 || countLine(parent, "subagent_done parent-sub-1") != 1 {
		t.Errorf("parent file = %q", parent)
	}
	if child[len(child)-1] != "session_end done" || countLine(child, "subagent_resumed") != 0 || countLine(child, "user_message") != 1 {
		t.Errorf("child file = %q", child)
	}
	for _, path := range []string{r.path, r.childPath()} {
		loaded := r.load(path)
		if loaded.Parked != nil {
			t.Errorf("%s: Parked = %+v, want nil", filepath.Base(path), loaded.Parked)
		}
		checkHistory(t, loaded.History)
	}
}

// TestResumeParked_ChildParksAgain parks the child at a second call: the
// parent parks on the same call and child, and the next resume finishes both.
func TestResumeParked_ChildParksAgain(t *testing.T) {
	r := newParkRig(t)
	first := r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("", "fake:c1"))

	p := r.start(&approver{park: []string{"c2"}}, toolTurn("", "fake:c2"))
	if err := p.a.ResumeParked(context.Background(), p.sess); !errors.Is(err, guard.ErrParked) {
		t.Fatalf("ResumeParked = %v, want ErrParked", err)
	}
	r.stop(p)
	if p.sess.Parked == nil || *p.sess.Parked != *first.sess.Parked {
		t.Errorf("Parked = %+v, want %+v", p.sess.Parked, first.sess.Parked)
	}
	parent := r.lines(r.path)
	if countLine(parent, "parked s1 parent-sub-1") != 2 || countLine(parent, "subagent_done parent-sub-1") != 0 {
		t.Errorf("parent file = %q", parent)
	}

	p = r.start(&approver{}, textTurns("child answer", "parent answer")...)
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("second ResumeParked: %v", err)
	}
	checkHistory(t, p.sess.History)
	if got := p.sess.History[2].Content[0].ResultText; !strings.HasPrefix(got, "child answer") {
		t.Errorf("s1 result = %q", got)
	}
}

// TestResumeParked_ChildCannotResume checks that the parent gets an error
// result and carries on when its child cannot carry on from the parked call.
func TestResumeParked_ChildCannotResume(t *testing.T) {
	cases := []struct {
		name     string
		damage   func(t *testing.T, path string)
		wantHint bool
	}{
		// The process died after the user allowed the call.
		{"no longer parked", func(t *testing.T, path string) {
			w := sessiontest.OpenWriter(t, path)
			w.Emit(session.Approval{ToolUseID: "c1", Outcome: "user_once"})
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"missing", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newParkRig(t)
			r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("", "fake:c1"))
			tc.damage(t, r.childPath())

			ap := &approver{}
			p := r.start(ap, textTurns("parent answer")...)
			if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
				t.Fatalf("ResumeParked: %v", err)
			}
			res := p.sess.History[2].Content[0]
			if !res.IsError || !strings.Contains(res.ResultText, "Subagent parent-sub-1 could not carry on") {
				t.Errorf("s1 result = %+v", res)
			}
			if got := strings.Contains(res.ResultText, `resume_id="parent-sub-1"`); got != tc.wantHint {
				t.Errorf("resume hint = %v, want %v: %q", got, tc.wantHint, res.ResultText)
			}
			if len(ap.asked) != 0 || p.sess.Parked != nil || lastTextIn(p.sess.History) != "parent answer" {
				t.Errorf("asked %v, Parked %+v, last reply %q", ap.asked, p.sess.Parked, lastTextIn(p.sess.History))
			}
		})
	}
}

// TestResumeParked_ChildPanicIsErrorResult panics inside the carried-on child,
// outside its own tools. As in a normal subagent call, the parent gets an
// error result and goes on.
func TestResumeParked_ChildPanicIsErrorResult(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("", "fake:c1"))

	p := r.start(&approver{}, textTurns("parent answer")...)
	p.fe.approvalFunc = func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		panic("prompt broke")
	}
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("ResumeParked: %v", err)
	}
	checkHistory(t, p.sess.History)
	if got := toolResultText(p.sess.History, "s1"); got != "tool panicked: prompt broke" {
		t.Errorf("s1 result = %q", got)
	}
	if got := lastTextIn(p.sess.History); got != "parent answer" || p.sess.Parked != nil {
		t.Errorf("last reply = %q, Parked = %+v", got, p.sess.Parked)
	}
}

// TestResumeParked_ChildQuotesOnlyThisRun parks a child in its second run and
// denies the call on resume: the result quotes the text of the parked message,
// not the reply of the first run.
func TestResumeParked_ChildQuotesOnlyThisRun(t *testing.T) {
	r := newParkRig(t)
	turns := [][]common.StreamEvent{toolTurn("", "subagent:s1"), textTurns("old answer")[0], textTurns("noted")[0]}
	p := r.start(&approver{}, turns...)
	if err := p.a.Run(context.Background(), p.sess); err != nil {
		t.Fatalf("Run: %v", err)
	}
	r.stop(p)

	second := toolTurn("", "subagent:s2")
	second[0].InputJSON = `{"task":"more","resume_id":"parent-sub-1"}`
	r.park(&approver{park: []string{"c2"}}, second, toolTurn("checking", "fake:c2"))

	p = r.start(&approver{deny: []string{"c2"}}, textTurns("parent answer")...)
	if err := p.a.ResumeParked(context.Background(), p.sess); err != nil {
		t.Fatalf("ResumeParked: %v", err)
	}
	got := toolResultText(p.sess.History, "s2")
	if !strings.Contains(got, "was stopped") || !strings.Contains(got, "checking") || strings.Contains(got, "old answer") {
		t.Errorf("s2 result = %q", got)
	}
	r.stop(p)
	if child := r.lines(r.childPath()); child[len(child)-1] != "session_end stopped" {
		t.Errorf("child file = %q", child)
	}
}

// TestSpawn_ResumeIDOnParkedChild gives a new task to a child that is still
// parked, because the parent's own call was cancelled. The calls the child
// left open get a result, so its request is valid.
func TestSpawn_ResumeIDOnParkedChild(t *testing.T) {
	r := newParkRig(t)
	r.park(&approver{park: []string{"c1"}}, toolTurn("", "subagent:s1"), toolTurn("", "fake:c1"))

	p := r.start(&approver{}, textTurns("child answer")...)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.a.ResumeParked(ctx, p.sess); !errors.Is(err, context.Canceled) {
		t.Fatalf("ResumeParked = %v, want Canceled", err)
	}
	text, isErr, err := p.a.Spawn(context.Background(), "try again", "", "parent-sub-1")
	if err != nil || isErr || !strings.HasPrefix(text, "child answer") {
		t.Fatalf("Spawn = %q, %v, %v", text, isErr, err)
	}
	checkHistory(t, p.client.Last().Messages)
	child := r.load(r.childPath())
	if child.Parked != nil {
		t.Errorf("child Parked = %+v, want nil", child.Parked)
	}
	checkHistory(t, child.History)
}

// toolResultText returns the text of the result of call id.
func toolResultText(hist []common.Message, id string) string {
	for _, msg := range hist {
		for _, b := range msg.Content {
			if b.Kind == common.BlockToolResult && b.ToolUseID == id {
				return b.ResultText
			}
		}
	}
	return ""
}
