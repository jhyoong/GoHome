package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// --- helpers ----------------------------------------------------------------

// oneTextTurnClient returns a fake client that responds with a single text
// message and end_turn. It is used to simulate the child agent completing.
func oneTextTurnClient(text string) *llmtest.Client {
	return &llmtest.Client{
		Turns: [][]common.StreamEvent{
			{
				{Kind: common.EventTextDelta, TextDelta: text},
				{Kind: common.EventTurnDone, StopReason: "end_turn"},
			},
		},
	}
}

// buildSpawnParent creates a parent Agent ready to call Spawn.
// The caller provides the client (for the child turn) and a tempDir for Home.
func buildSpawnParent(t *testing.T, client common.Client, home string) *Agent {
	t.Helper()
	g := compileYoloGuard(t)
	fe := &fakeRecorder{}

	// Simulate a parent session at depth 0.
	parentSess := session.NewSession("parent-sess", home, "model", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(parentSess, nil, client), // no parent writer for basic Spawn test
		Prompt:   sysprompt.Prompt{Identity: "parent system"},
		Home:     home,
	}
	return a
}

// TestSpawn_DepthCheck verifies that a subagent (depth >= 1) cannot spawn.
func TestSpawn_DepthCheck(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("irrelevant")
	a := buildSpawnParent(t, client, home)

	// Force parent session to depth 1 (simulates running inside a subagent).
	a.State.Session().Depth = 1

	_, isError, err := a.Spawn(context.Background(), "nested task", "", "")
	if err == nil {
		t.Fatal("Spawn: expected error for depth >= 1, got nil")
	}
	if !isError {
		t.Errorf("Spawn: isError = false, want true for depth error")
	}
}

// childJSONLFiles returns every child session file under home/sessions.
func childJSONLFiles(home string) []string {
	var files []string
	_ = filepath.Walk(filepath.Join(home, "sessions"), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".jsonl") {
			files = append(files, p)
		}
		return nil
	})
	return files
}

// childJSONL returns the only child session file under home/sessions.
func childJSONL(t *testing.T, home string) string {
	t.Helper()
	files := childJSONLFiles(home)
	if len(files) != 1 {
		t.Fatalf("child JSONL files under %s/sessions = %v, want exactly one", home, files)
	}
	return files[0]
}

// jsonString decodes the string field key of a JSONL line.
func jsonString(m map[string]json.RawMessage, key string) string {
	var s string
	_ = json.Unmarshal(m[key], &s)
	return s
}

// TestSpawn_Files verifies the happy path: the result text, the markers in
// the parent JSONL, and the events in the child JSONL.
func TestSpawn_Files(t *testing.T) {
	home := t.TempDir()
	a, parentPath := spawnParentWithWriter(t, home, oneTextTurnClient("child answer"))

	resultText, isError, err := a.Spawn(context.Background(), "the task", "", "")
	if err != nil {
		t.Fatalf("Spawn: unexpected error: %v", err)
	}
	if isError {
		t.Errorf("Spawn: isError = true, want false")
	}
	if !strings.HasPrefix(resultText, "child answer"+"\n\n[subagent ") {
		t.Errorf("Spawn: resultText = %q, want %q", resultText, "child answer")
	}

	// Close the parent writer to flush all events before reading.
	if err := a.State.Writer().Close(); err != nil {
		t.Fatalf("writer Close: %v", err)
	}

	t.Run("parent markers", func(t *testing.T) {
		var foundSpawn, foundDone bool
		var spawnChildID, doneChildID string
		for _, m := range readJSONLLines(t, parentPath) {
			switch jsonString(m, "type") {
			case "subagent_spawn":
				foundSpawn = true
				spawnChildID = jsonString(m, "childId")
				if task := jsonString(m, "task"); task != "the task" {
					t.Errorf("subagent_spawn task: got %q, want %q", task, "the task")
				}
			case "subagent_done":
				foundDone = true
				doneChildID = jsonString(m, "childId")
				var isErr bool
				if err := json.Unmarshal(m["isError"], &isErr); err != nil {
					t.Errorf("subagent_done isError unmarshal: %v", err)
				}
				if isErr {
					t.Errorf("subagent_done isError: got true, want false")
				}
			}
		}
		if !foundSpawn {
			t.Errorf("no subagent_spawn event found in parent JSONL")
		}
		if !foundDone {
			t.Errorf("no subagent_done event found in parent JSONL")
		}
		if spawnChildID != doneChildID {
			t.Errorf("childId mismatch: spawn=%q done=%q", spawnChildID, doneChildID)
		}
		if spawnChildID == "" {
			t.Errorf("childId is empty")
		}
	})

	t.Run("child events", func(t *testing.T) {
		counts := map[string]int{}
		var endReason string
		for _, m := range readJSONLLines(t, childJSONL(t, home)) {
			typ := jsonString(m, "type")
			counts[typ]++
			switch typ {
			case "user_message":
				raw, ok := m["content"]
				if !ok {
					t.Errorf("user_message missing content field")
				} else if !strings.Contains(string(raw), "the task") {
					t.Errorf("user_message content does not contain task text %q; got %s", "the task", string(raw))
				}
			case "session_end":
				endReason = jsonString(m, "reason")
			}
		}
		for _, typ := range []string{"session_start", "assistant_message", "user_message"} {
			if counts[typ] == 0 {
				t.Errorf("child JSONL missing %s", typ)
			}
		}
		if counts["session_end"] != 1 {
			t.Errorf("child JSONL: got %d session_end events, want exactly 1", counts["session_end"])
		}
		if endReason != "done" {
			t.Errorf("child JSONL: session_end reason = %q, want %q", endReason, "done")
		}
	})
}

// TestSpawn_IncrementingChildIDs verifies that successive Spawn calls generate
// <parentID>-sub-1, <parentID>-sub-2, ... IDs.
func TestSpawn_IncrementingChildIDs(t *testing.T) {
	home := t.TempDir()
	// Two sequential turns for two spawns.
	client := &llmtest.Client{
		Turns: [][]common.StreamEvent{
			{{Kind: common.EventTextDelta, TextDelta: "first"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
			{{Kind: common.EventTextDelta, TextDelta: "second"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
		},
	}
	a := buildSpawnParent(t, client, home)

	r1, _, err := a.Spawn(context.Background(), "task1", "", "")
	if err != nil {
		t.Fatalf("Spawn 1: %v", err)
	}
	r2, _, err := a.Spawn(context.Background(), "task2", "", "")
	if err != nil {
		t.Fatalf("Spawn 2: %v", err)
	}

	if !strings.HasPrefix(r1, "first\n\n[subagent ") {
		t.Errorf("r1 = %q, want 'first'", r1)
	}
	if !strings.HasPrefix(r2, "second\n\n[subagent ") {
		t.Errorf("r2 = %q, want 'second'", r2)
	}

	// Two JSONL files under sessions.
	files := childJSONLFiles(home)
	if len(files) != 2 {
		t.Errorf("expected 2 child JSONL files, got %d: %v", len(files), files)
	}
}

// eventKinds returns a slice of EventKind strings for test diagnostics.
func eventKinds(events []Event) []string {
	out := make([]string, len(events))
	for i, ev := range events {
		out[i] = string(ev.Kind)
	}
	return out
}

// readJSONLLines opens path and returns each decoded JSON line as a map.
func readJSONLLines(t *testing.T, path string) []map[string]json.RawMessage {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()

	var out []map[string]json.RawMessage
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("unmarshal JSONL line: %v\nraw: %s", err, line)
		}
		out = append(out, m)
	}
	return out
}

// TestSpawn_ChildIDsUniqueAcrossAgents checks that two agents
// (two runs) spawning on the same day must not write to the same child file.
func TestSpawn_ChildIDsUniqueAcrossAgents(t *testing.T) {
	home := t.TempDir()

	var childIDs []string
	for _, parentID := range []string{"aaaaaaaa", "bbbbbbbb"} {
		a := buildSpawnParent(t, oneTextTurnClient("ok"), home)
		a.State.Session().ID = parentID
		if _, _, err := a.Spawn(context.Background(), "task", "", ""); err != nil {
			t.Fatalf("Spawn for %s: %v", parentID, err)
		}
		fe := a.Frontend.(*fakeRecorder)
		for _, ev := range fe.events {
			if ev.Kind == EventSessionStarted {
				childIDs = append(childIDs, ev.SessionID)
			}
		}
	}

	want := []string{"aaaaaaaa-sub-1", "bbbbbbbb-sub-1"}
	if len(childIDs) != 2 || childIDs[0] != want[0] || childIDs[1] != want[1] {
		t.Fatalf("child IDs = %v, want %v", childIDs, want)
	}

	// Each child has its own file containing exactly one session_start.
	children, err := session.ListChildren(home, home, "aaaaaaaa")
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != 1 || children[0].ID != "aaaaaaaa-sub-1" {
		t.Fatalf("ListChildren(aaaaaaaa) = %+v, want one child aaaaaaaa-sub-1", children)
	}
	data, err := os.ReadFile(children[0].Path)
	if err != nil {
		t.Fatalf("read child file: %v", err)
	}
	if n := strings.Count(string(data), `"type":"session_start"`); n != 1 {
		t.Errorf("child file has %d session_start lines, want 1", n)
	}
}

// TestSpawn_ChildDoesNotReadParentSteer verifies that a steer typed while a
// subagent runs stays in the parent's steer channel. The child must not read
// it; the parent picks it up after the subagent returns.
func TestSpawn_ChildDoesNotReadParentSteer(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("child answer")
	a := buildSpawnParent(t, client, home)

	steerCh := make(chan string, 1)
	steerCh <- "steer for the parent"
	a.Frontend.(*fakeRecorder).steerCh = steerCh

	if _, _, err := a.Spawn(context.Background(), "do thing", "", ""); err != nil {
		t.Fatalf("Spawn: unexpected error: %v", err)
	}

	if len(client.Requests()) != 1 {
		t.Errorf("Stream call count = %d, want 1 (child must not act on the steer)", len(client.Requests()))
	}
	select {
	case got := <-steerCh:
		if got != "steer for the parent" {
			t.Errorf("steer = %q, want %q", got, "steer for the parent")
		}
	default:
		t.Error("child read the parent's steer message")
	}
}

// TestSpawn_SkipsChildIDOnDisk checks that a child file written before
// a crash, with no subagent_spawn marker in the parent, must not be reused.
func TestSpawn_SkipsChildIDOnDisk(t *testing.T) {
	home := t.TempDir()
	path := session.SessionPath(home, home, "parent-sess-sub-1", time.Now().UTC())
	w := sessiontest.OpenWriter(t, path)
	w.Emit(session.SessionStart{ID: "parent-sess-sub-1", ParentID: "parent-sess", CWD: home, Depth: 1, StartedAt: time.Now().UTC()})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	a := buildSpawnParent(t, oneTextTurnClient("ok"), home)
	if _, _, err := a.Spawn(context.Background(), "task", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	var got string
	for _, ev := range a.Frontend.(*fakeRecorder).events {
		if ev.Kind == EventSessionStarted {
			got = ev.SessionID
		}
	}
	if got != "parent-sess-sub-2" {
		t.Errorf("child ID = %q, want parent-sess-sub-2", got)
	}
}

// TestSpawn_RecordsParentToolUseID checks that the child's session_start
// records the tool_use ID of the parent's subagent call, so a resume can
// link the child to the right entry.
func TestSpawn_RecordsParentToolUseID(t *testing.T) {
	home := t.TempDir()
	a := buildSpawnParent(t, oneTextTurnClient("ok"), home)
	ctx := tools.WithToolUseID(context.Background(), "tu42")
	if _, _, err := a.Spawn(ctx, "task", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	children, err := session.ListChildren(home, home, "parent-sess")
	if err != nil || len(children) != 1 {
		t.Fatalf("ListChildren = %v, %v; want one child", children, err)
	}
	child, err := session.Load(children[0].Path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if child.ParentToolUseID != "tu42" {
		t.Errorf("ParentToolUseID = %q, want tu42", child.ParentToolUseID)
	}
}

// TestSpawn_SessionStartedCarriesParentLink checks that EventSessionStarted
// names the parent session and the parent's subagent tool_use ID, so the
// TUI can link the child to the exact tool entry.
func TestSpawn_SessionStartedCarriesParentLink(t *testing.T) {
	home := t.TempDir()
	a := buildSpawnParent(t, oneTextTurnClient("ok"), home)
	ctx := tools.WithToolUseID(context.Background(), "tu42")
	if _, _, err := a.Spawn(ctx, "task", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	var started *Event
	for _, ev := range a.Frontend.(*fakeRecorder).events {
		if ev.Kind == EventSessionStarted {
			started = &ev
		}
	}
	if started == nil {
		t.Fatal("no EventSessionStarted emitted")
	}
	if started.ToolCallID != "tu42" {
		t.Errorf("ToolCallID = %q, want tu42", started.ToolCallID)
	}
	if started.ParentSessionID != "parent-sess" {
		t.Errorf("ParentSessionID = %q, want parent-sess", started.ParentSessionID)
	}
}

// childSteerRecorder is a fakeRecorder that also implements ChildSteerer.
// When lateSteer is set, it sends that text on the child steer channel as
// soon as the child run ends, after the child's last steer check.
type childSteerRecorder struct {
	fakeRecorder
	childSteer chan string
	lateSteer  string
}

func (f *childSteerRecorder) ChildSteerCh() <-chan string { return f.childSteer }

func (f *childSteerRecorder) Emit(id string, ev Event) {
	f.fakeRecorder.Emit(id, ev)
	if f.lateSteer != "" && ev.Kind == EventRunDone && id != "parent-sess" {
		f.childSteer <- f.lateSteer
		f.lateSteer = ""
	}
}

// TestSpawn_ChildReadsChildSteer checks ADR-002: a steer sent to the running
// child reaches the child agent, which starts another turn with it.
func TestSpawn_ChildReadsChildSteer(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		{{Kind: common.EventTextDelta, TextDelta: "first"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
		{{Kind: common.EventTextDelta, TextDelta: "steered"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
	}}
	a := buildSpawnParent(t, client, home)
	fe := &childSteerRecorder{childSteer: make(chan string, 1)}
	fe.childSteer <- "steer for the child"
	a.Frontend = fe

	got, isErr, err := a.Spawn(context.Background(), "do thing", "", "")
	if err != nil || isErr {
		t.Fatalf("Spawn: isErr=%v err=%v", isErr, err)
	}
	if len(client.Requests()) != 2 {
		t.Errorf("Stream call count = %d, want 2 (child must act on its steer)", len(client.Requests()))
	}
	if !strings.HasPrefix(got, "steered\n\n[subagent ") {
		t.Errorf("result = %q, want %q", got, "steered")
	}
}

// TestSpawn_DropsLateChildSteer checks that a steer that arrives after the
// child's last steer check is not left for the next child. The agent sends
// no delivered event for it; the frontend gives it back to the user.
func TestSpawn_DropsLateChildSteer(t *testing.T) {
	home := t.TempDir()
	a := buildSpawnParent(t, oneTextTurnClient("ok"), home)
	fe := &childSteerRecorder{childSteer: make(chan string, 1), lateSteer: "too late"}
	a.Frontend = fe

	if _, _, err := a.Spawn(context.Background(), "do thing", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	select {
	case s := <-fe.childSteer:
		t.Errorf("late steer %q left in the child steer channel", s)
	default:
	}
	if ev, ok := fe.first(EventSteerDelivered); ok {
		t.Errorf("late steer reported as delivered: %q", ev.SteerText)
	}
}

// --- stop and error results --------------------------------------------------

// failSecondClient replays first, then fails every later Stream call.
func failSecondClient(first []common.StreamEvent) *llmtest.Client {
	return &llmtest.Client{Turns: [][]common.StreamEvent{first}, Err: errors.New("boom")}
}

func shellCallTurn(text string) []common.StreamEvent {
	return []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: text},
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{"command":"rm x"}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
}

func spawnAgentWith(t *testing.T, client common.Client, fe *fakeRecorder, g *guard.Guard) *Agent {
	t.Helper()
	home := t.TempDir()
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "shell", content: "ran"})
	parentSess := session.NewSession("parent", home, "model", "anthropic")
	return &Agent{
		Tools:    reg,
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(parentSess, nil, client),
		Prompt:   sysprompt.Prompt{Identity: "system"},
		Home:     home,
	}
}

const stoppedWant = "Subagent parent-sub-1 was stopped: the user denied shell \"rm x\". " +
	"This was a user decision, do not retry the same call.\n" +
	"Last reply from the subagent:\nworking on it\n" +
	"To continue this subagent, call subagent with resume_id=\"parent-sub-1\" and a new task."

func TestSpawnDenyStopEndsOnlyChild(t *testing.T) {
	// Parent turn 1 calls subagent; the child asks to run shell and is denied;
	// parent turn 2 must still happen.
	parentTurn1 := []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "p1", ToolName: "subagent", InputJSON: `{"task":"go"}`},
		{Kind: common.EventTurnDone, StopReason: "tool_use"},
	}
	parentTurn2 := []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "parent done"},
		{Kind: common.EventTurnDone, StopReason: "end_turn"},
	}
	client := &llmtest.Client{Turns: [][]common.StreamEvent{parentTurn1, shellCallTurn("working on it"), parentTurn2}}
	fe := &fakeRecorder{approvalFunc: func(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		if req.Tool == "subagent" {
			return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
		}
		return guard.ApprovalDecision{Outcome: guard.Deny}, nil
	}}
	a := spawnAgentWith(t, client, fe, askGuard(t, fe))
	a.Tools.Register(tools.NewSubagentTool(a))
	sess := a.State.Session()
	sess.History = []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}}

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("parent Run: %v", err)
	}
	if len(client.Requests()) != 3 {
		t.Errorf("Stream calls = %d, want 3 (parent continued)", len(client.Requests()))
	}
	var got string
	for _, m := range sess.History {
		for _, b := range m.Content {
			if m.Role == common.RoleTool && b.ToolUseID == "p1" {
				got = b.ResultText
				if b.IsError {
					t.Errorf("subagent result IsError = true, want false")
				}
			}
		}
	}
	if got != stoppedWant {
		t.Errorf("result = %q\nwant %q", got, stoppedWant)
	}
}

func TestSpawnErrorKeepsLastReply(t *testing.T) {
	client := failSecondClient(shellCallTurn("partial findings"))
	a := spawnAgentWith(t, client, &fakeRecorder{}, compileYoloGuard(t))

	text, isError, err := a.Spawn(context.Background(), "task", "", "")
	if err != nil {
		t.Fatalf("Spawn err = %v, want nil", err)
	}
	if !isError {
		t.Error("isError = false, want true")
	}
	if !strings.HasPrefix(text, "Subagent parent-sub-1 failed: ") || !strings.Contains(text, "boom") {
		t.Errorf("text = %q", text)
	}
	if !strings.Contains(text, "Last reply from the subagent:\npartial findings\n") {
		t.Errorf("missing last reply: %q", text)
	}
	if strings.Contains(text, runFailedPrefix) {
		t.Errorf("text leaks run-failed message: %q", text)
	}
	if !strings.HasSuffix(text, `To continue this subagent, call subagent with resume_id="parent-sub-1" and a new task.`) {
		t.Errorf("missing resume hint: %q", text)
	}
}

func TestSpawnDoneHasResumeHint(t *testing.T) {
	a := buildSpawnParent(t, oneTextTurnClient("child answer"), t.TempDir())
	text, isError, err := a.Spawn(context.Background(), "do thing", "", "")
	if err != nil || isError {
		t.Fatalf("err=%v isError=%v", err, isError)
	}
	want := "child answer\n\n[subagent parent-sess-sub-1. To continue it, call subagent with resume_id=\"parent-sess-sub-1\" and a new task.]"
	if text != want {
		t.Errorf("text = %q, want %q", text, want)
	}
}

// TestSpawnCapsLongReply checks that a child reply over 50,000 bytes is cut
// at a UTF-8 boundary, with a note and the resume hint, on the done and the
// error paths.
func TestSpawnCapsLongReply(t *testing.T) {
	// The 2-byte "é" starts at byte 49,999, so a cut at 50,000 would split it.
	long := strings.Repeat("a", 49999) + "é" + strings.Repeat("b", 10000)
	kept := strings.Repeat("a", 49999)
	note := "\n\n[The reply was cut at 50000 bytes. Resume the subagent to get the rest.]"
	cases := []struct {
		name   string
		client *llmtest.Client
		want   string // text that must appear in the result
	}{
		{name: "done", client: oneTextTurnClient(long), want: kept + note + "\n\n[subagent "},
		{name: "error", client: failSecondClient(shellCallTurn(long)), want: "Last reply from the subagent:\n" + kept + note + "\nTo continue"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := spawnAgentWith(t, tc.client, &fakeRecorder{}, compileYoloGuard(t))
			text, _, err := a.Spawn(context.Background(), "task", "", "")
			if err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			if !strings.Contains(text, tc.want) {
				t.Errorf("result does not hold the cut reply, note and hint; len %d, end %q", len(text), text[max(0, len(text)-200):])
			}
			if strings.Contains(text, "é") || strings.Contains(text, "bbb") {
				t.Errorf("result keeps text past the cut")
			}
		})
	}
}

// TestSpawnCapsErrorAndDeniedCall checks that a long error text or a long
// denied call is cut too, so the result stays small and keeps the hint.
func TestSpawnCapsErrorAndDeniedCall(t *testing.T) {
	huge := strings.Repeat("x", 100000)
	hint := `To continue this subagent, call subagent with resume_id="parent-sub-1" and a new task.`
	t.Run("error", func(t *testing.T) {
		client := &llmtest.Client{Turns: [][]common.StreamEvent{shellCallTurn("partial")}, Err: errors.New(huge)}
		a := spawnAgentWith(t, client, &fakeRecorder{}, compileYoloGuard(t))
		text, _, err := a.Spawn(context.Background(), "task", "", "")
		if err != nil {
			t.Fatalf("Spawn: %v", err)
		}
		if len(text) > 3000 || !strings.HasSuffix(text, hint) || !strings.Contains(text, "[cut at 2000 bytes]") {
			t.Errorf("len %d, end %q", len(text), text[max(0, len(text)-200):])
		}
	})
	t.Run("denied", func(t *testing.T) {
		turn := []common.StreamEvent{
			{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{"command":"` + huge + `"}`},
			{Kind: common.EventTurnDone, StopReason: "tool_use"},
		}
		fe := &fakeRecorder{approvalFunc: func(context.Context, guard.ApprovalRequest) (guard.ApprovalDecision, error) {
			return guard.ApprovalDecision{Outcome: guard.Deny}, nil
		}}
		a := spawnAgentWith(t, &llmtest.Client{Turns: [][]common.StreamEvent{turn}}, fe, askGuard(t, fe))
		text, _, err := a.Spawn(context.Background(), "task", "", "")
		if err != nil {
			t.Fatalf("Spawn: %v", err)
		}
		if len(text) > 3000 || !strings.HasSuffix(text, hint) || !strings.Contains(text, "[cut at 2000 bytes]") {
			t.Errorf("len %d, end %q", len(text), text[max(0, len(text)-200):])
		}
	})
}

// cancelOnRunDone is a frontend that calls cancel when a run ends, after its
// result is decided.
type cancelOnRunDone struct {
	fakeRecorder
	cancel context.CancelFunc
}

func (f *cancelOnRunDone) Emit(id string, ev Event) {
	f.fakeRecorder.Emit(id, ev)
	if ev.Kind == EventRunDone {
		f.cancel()
	}
}

// TestSpawnCancelAfterChildDoneKeepsReply checks that a cancel that comes
// after the child run returned without error keeps the child's reply and the
// resume hint.
func TestSpawnCancelAfterChildDoneKeepsReply(t *testing.T) {
	a := buildSpawnParent(t, oneTextTurnClient("child answer"), t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fe := &cancelOnRunDone{cancel: cancel}
	a.Frontend = fe

	text, isError, err := a.Spawn(ctx, "do thing", "", "")
	if err != nil || isError {
		t.Fatalf("Spawn: isError=%v err=%v, want the child's reply", isError, err)
	}
	want := "child answer\n\n[subagent parent-sess-sub-1. To continue it, call subagent with resume_id=\"parent-sess-sub-1\" and a new task.]"
	if text != want {
		t.Errorf("text = %q, want %q", text, want)
	}
	if ev, _ := fe.first(EventSessionEnded); ev.EndReason != "done" {
		t.Errorf("EndReason = %q, want done", ev.EndReason)
	}
}

func TestSpawnEndReasons(t *testing.T) {
	var started <-chan struct{} // set by the "cancelled" case
	cases := []struct {
		name      string
		reason    string
		sessionID string
		wantErr   bool
		cancel    bool
		setup     func(t *testing.T) (*Agent, *fakeRecorder)
	}{
		{name: "done", reason: "done", sessionID: "parent-sess-sub-1", setup: func(t *testing.T) (*Agent, *fakeRecorder) {
			a := buildSpawnParent(t, oneTextTurnClient("done"), t.TempDir())
			return a, a.Frontend.(*fakeRecorder)
		}},
		{name: "stopped", reason: "stopped", sessionID: "parent-sub-1", setup: func(t *testing.T) (*Agent, *fakeRecorder) {
			fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.Deny}}
			client := &llmtest.Client{Turns: [][]common.StreamEvent{shellCallTurn("working on it")}}
			return spawnAgentWith(t, client, fe, askGuard(t, fe)), fe
		}},
		{name: "error", reason: "error", sessionID: "parent-sub-1", setup: func(t *testing.T) (*Agent, *fakeRecorder) {
			fe := &fakeRecorder{}
			client := failSecondClient(shellCallTurn("x"))
			return spawnAgentWith(t, client, fe, compileYoloGuard(t)), fe
		}},
		{name: "cancelled", reason: "cancelled", sessionID: "parent-sub-1", wantErr: true, cancel: true, setup: func(t *testing.T) (*Agent, *fakeRecorder) {
			fe := &fakeRecorder{}
			var client common.Client
			client, started = llmtest.Blocking(t)
			return spawnAgentWith(t, client, fe, compileYoloGuard(t)), fe
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, fe := tc.setup(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				go func() {
					<-started
					cancel()
				}()
			}
			_, _, err := a.Spawn(ctx, "task", "", "")
			if tc.wantErr != (err != nil) {
				t.Fatalf("Spawn error = %v, wantErr %v", err, tc.wantErr)
			}
			found := false
			for _, ev := range fe.events {
				if ev.Kind == EventSessionEnded {
					found = true
					if ev.SessionID != tc.sessionID {
						t.Errorf("EventSessionEnded.SessionID = %q, want %q", ev.SessionID, tc.sessionID)
					}
					if ev.EndReason != tc.reason {
						t.Errorf("event EndReason = %q, want %q", ev.EndReason, tc.reason)
					}
				}
			}
			if !found {
				t.Fatalf("no EventSessionEnded; got kinds: %v", eventKinds(fe.events))
			}
			lines := readJSONLLines(t, childJSONL(t, a.Home))
			last := lines[len(lines)-1]
			if typ, reason := jsonString(last, "type"), jsonString(last, "reason"); typ != "session_end" || reason != tc.reason {
				t.Errorf("last line type=%q reason=%q, want session_end/%q (%v)", typ, reason, tc.reason, last)
			}
		})
	}
}

// --- resume -----------------------------------------------------------------

// spawnParentWithWriter builds a parent agent with a real parent writer and
// a client that records the system prompt and messages of every request.
func spawnParentWithWriter(t *testing.T, home string, client *llmtest.Client) (*Agent, string) {
	t.Helper()
	parentPath := filepath.Join(home, "parent.jsonl")
	pw := sessiontest.OpenWriter(t, parentPath)
	parentSess := session.NewSession("parent-sess", home, "model", "anthropic")
	return &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    compileYoloGuard(t),
		Frontend: &fakeRecorder{},
		State:    NewSessionState(parentSess, pw, client),
		Prompt:   sysprompt.Prompt{Identity: "parent system"},
		Home:     home,
	}, parentPath
}

func textTurns(texts ...string) [][]common.StreamEvent {
	var seqs [][]common.StreamEvent
	for _, s := range texts {
		seqs = append(seqs, []common.StreamEvent{
			{Kind: common.EventTextDelta, TextDelta: s},
			{Kind: common.EventTurnDone, StopReason: "end_turn"},
		})
	}
	return seqs
}

func lineTypes(lines []map[string]json.RawMessage) []string {
	var out []string
	for _, l := range lines {
		var typ string
		_ = json.Unmarshal(l["type"], &typ)
		out = append(out, typ)
	}
	return out
}

func TestSpawnResume(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: textTurns("first answer", "second answer")}
	a, parentPath := spawnParentWithWriter(t, home, client)

	ctx1 := tools.WithToolUseID(context.Background(), "tu1")
	if _, _, err := a.Spawn(ctx1, "first task", "be brief", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	ctx2 := tools.WithToolUseID(context.Background(), "tu2")
	text, isError, err := a.Spawn(ctx2, "more", "ignored prompt", "parent-sess-sub-1")
	if err != nil || isError {
		t.Fatalf("resume: err=%v isError=%v text=%q", err, isError, text)
	}
	if !strings.HasPrefix(text, "second answer\n\n[subagent parent-sess-sub-1.") {
		t.Errorf("text = %q", text)
	}

	if len(client.Requests()) != 2 {
		t.Fatalf("requests = %d, want 2", len(client.Requests()))
	}
	if client.Requests()[1].System != "be brief" {
		t.Errorf("resumed system prompt = %q, want %q", client.Requests()[1].System, "be brief")
	}
	msgs := client.Requests()[1].Messages
	if len(msgs) != 3 {
		t.Fatalf("resumed request has %d messages, want 3: %+v", len(msgs), msgs)
	}
	if msgs[0].Content[0].Text != "first task" || msgs[1].Content[0].Text != "first answer" || msgs[2].Content[0].Text != "more" {
		t.Errorf("resumed messages = %+v", msgs)
	}

	// One child file only, with a subagent_resumed line for tu2.
	children, err := session.ListChildren(home, home, "parent-sess")
	if err != nil || len(children) != 1 {
		t.Fatalf("ListChildren = %v, %v; want one child", children, err)
	}
	lines := readJSONLLines(t, children[0].Path)
	found := false
	for _, l := range lines {
		var typ, tu string
		_ = json.Unmarshal(l["type"], &typ)
		_ = json.Unmarshal(l["parentToolUseId"], &tu)
		if typ == "subagent_resumed" && tu == "tu2" {
			found = true
		}
	}
	if !found {
		t.Errorf("no subagent_resumed line with tu2; types = %v", lineTypes(lines))
	}
	child, err := session.Load(children[0].Path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	hist := child.History
	if child.SystemPrompt != "be brief" {
		t.Errorf("saved system prompt = %q", child.SystemPrompt)
	}
	if len(hist) != 4 {
		t.Errorf("child history on disk = %d messages, want 4", len(hist))
	}

	// Parent file: second subagent_spawn has resumed: true.
	_ = a.State.Writer().Close()
	var resumed []bool
	for _, l := range readJSONLLines(t, parentPath) {
		var typ string
		_ = json.Unmarshal(l["type"], &typ)
		if typ != "subagent_spawn" {
			continue
		}
		var r bool
		_ = json.Unmarshal(l["resumed"], &r)
		resumed = append(resumed, r)
	}
	if len(resumed) != 2 || resumed[0] || !resumed[1] {
		t.Errorf("parent subagent_spawn resumed flags = %v, want [false true]", resumed)
	}

	// EventSessionStarted for the resume carries the child ID and tu2.
	ok := false
	for _, ev := range a.Frontend.(*fakeRecorder).events {
		if ev.Kind == EventSessionStarted && ev.ToolCallID == "tu2" {
			ok = ev.SessionID == "parent-sess-sub-1" && ev.ParentSessionID == "parent-sess"
		}
	}
	if !ok {
		t.Error("no EventSessionStarted for the resumed child with tool call tu2")
	}
}

func TestSpawnNewWithoutSystemPromptOmitsIt(t *testing.T) {
	home := t.TempDir()
	a := buildSpawnParent(t, oneTextTurnClient("ok"), home)
	if _, _, err := a.Spawn(context.Background(), "task", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	children, _ := session.ListChildren(home, home, "parent-sess")
	if len(children) != 1 {
		t.Fatalf("children = %v", children)
	}
	if _, ok := readJSONLLines(t, children[0].Path)[0]["systemPrompt"]; ok {
		t.Error("session_start has systemPrompt although none was supplied")
	}
}

func TestSpawnResumeUnknownID(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: textTurns("other child")}
	a := buildSpawnParent(t, client, home)

	_, isError, err := a.Spawn(context.Background(), "more", "", "nope")
	if err == nil || err.Error() != `subagent "nope" is not a subagent of this session` {
		t.Errorf("err = %v", err)
	}
	if !isError {
		t.Error("isError = false, want true")
	}

	// A child of another session in the same cwd.
	other := buildSpawnParent(t, client, home)
	other.State = NewSessionState(session.NewSession("other-sess", home, "model", "anthropic"), nil, client)
	if _, _, err := other.Spawn(context.Background(), "t", "", ""); err != nil {
		t.Fatalf("other Spawn: %v", err)
	}
	_, _, err = a.Spawn(context.Background(), "more", "", "other-sess-sub-1")
	if err == nil || err.Error() != `subagent "other-sess-sub-1" is not a subagent of this session` {
		t.Errorf("err = %v", err)
	}
}

func TestSpawnResumeModelChange(t *testing.T) {
	for _, tc := range []struct {
		name         string
		switchModel  bool
		wantChanges  int
		wantModel    string
		wantModelCfg string
	}{
		{name: "model switched", switchModel: true, wantChanges: 1, wantModel: "model-2", wantModelCfg: "openai"},
		{name: "same model", wantChanges: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			client := &llmtest.Client{Turns: textTurns("a", "b")}
			a, _ := spawnParentWithWriter(t, home, client)
			if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			if tc.switchModel {
				ms := a.State.ModelSettings()
				ms.Name, ms.ConfigName = "model-2", "openai"
				a.State.SetModelSettings(ms)
			}
			if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
				t.Fatalf("resume: %v", err)
			}
			children, _ := session.ListChildren(home, home, "parent-sess")
			if len(children) != 1 {
				t.Fatalf("children = %v", children)
			}
			var model, cfg string
			changes := 0
			for _, l := range readJSONLLines(t, children[0].Path) {
				var typ string
				_ = json.Unmarshal(l["type"], &typ)
				if typ == "model_change" {
					changes++
					_ = json.Unmarshal(l["model"], &model)
					_ = json.Unmarshal(l["modelConfig"], &cfg)
				}
			}
			if changes != tc.wantChanges {
				t.Errorf("%d model_change lines, want %d", changes, tc.wantChanges)
			}
			if model != tc.wantModel || cfg != tc.wantModelCfg {
				t.Errorf("model_change = %q/%q, want %q/%q", model, cfg, tc.wantModel, tc.wantModelCfg)
			}
			if tc.switchModel {
				child, _ := session.Load(children[0].Path)
				if child.Model != "model-2" {
					t.Errorf("loaded child model = %q", child.Model)
				}
			}
		})
	}
}

func TestSpawnResumeFailureIgnoresEarlierRun(t *testing.T) {
	cases := []struct {
		name   string
		client common.Client
	}{
		{"earlier run answered", failSecondClient([]common.StreamEvent{
			{Kind: common.EventTextDelta, TextDelta: "first answer"},
			{Kind: common.EventTurnDone, StopReason: "end_turn"},
		})},
		{"earlier run failed", &llmtest.Client{Err: errors.New("boom")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := spawnAgentWith(t, tc.client, &fakeRecorder{}, compileYoloGuard(t))
			if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			text, isError, err := a.Spawn(context.Background(), "more", "", "parent-sub-1")
			if err != nil || !isError {
				t.Fatalf("resume: err=%v isError=%v", err, isError)
			}
			if !strings.Contains(text, "Last reply from the subagent:\n(none)\n") {
				t.Errorf("text = %q, want last reply (none)", text)
			}
			if strings.Contains(text, "first answer") || strings.Contains(text, "[Run failed]") {
				t.Errorf("text quotes the earlier run: %q", text)
			}
		})
	}
}

func TestSpawnResumeEmptyReply(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		{{Kind: common.EventTextDelta, TextDelta: "first answer"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
		{{Kind: common.EventTurnDone, StopReason: "end_turn"}},
	}}
	a := buildSpawnParent(t, client, t.TempDir())
	if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	text, isError, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1")
	if err != nil || isError {
		t.Fatalf("resume: err=%v isError=%v", err, isError)
	}
	if !strings.HasPrefix(text, "(no text reply)\n\n[subagent parent-sess-sub-1.") {
		t.Errorf("text = %q, want (no text reply)", text)
	}
}

func TestSpawnResumeAfterStop(t *testing.T) {
	client := &llmtest.Client{Turns: [][]common.StreamEvent{
		shellCallTurn("working on it"),
		{{Kind: common.EventTextDelta, TextDelta: "resumed reply"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
	}}
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.Deny}}
	a := spawnAgentWith(t, client, fe, askGuard(t, fe))
	text, _, err := a.Spawn(context.Background(), "t", "", "")
	if err != nil || !strings.Contains(text, "was stopped") {
		t.Fatalf("first run: err=%v text=%q", err, text)
	}

	text, isError, err := a.Spawn(context.Background(), "more", "", "parent-sub-1")
	if err != nil || isError {
		t.Fatalf("resume: err=%v isError=%v text=%q", err, isError, text)
	}
	if !strings.HasPrefix(text, "resumed reply\n\n[subagent parent-sub-1.") {
		t.Errorf("text = %q", text)
	}
	if len(client.Requests()) != 2 {
		t.Fatalf("requests = %d, want 2", len(client.Requests()))
	}
	msgs := client.Requests()[1].Messages
	if len(msgs) != 4 {
		t.Fatalf("resumed request has %d messages, want 4 (task, tool_use, tool result, more): %+v", len(msgs), msgs)
	}
	if msgs[1].Role != common.RoleAssistant || msgs[2].Role != common.RoleTool {
		t.Errorf("roles = %v %v, want assistant then tool", msgs[1].Role, msgs[2].Role)
	}
	var useID, resultID string
	for _, b := range msgs[1].Content {
		if b.Kind == common.BlockToolUse {
			useID = b.ToolUseID
		}
	}
	for _, b := range msgs[2].Content {
		if b.Kind == common.BlockToolResult {
			resultID = b.ToolUseID
		}
	}
	if useID == "" || useID != resultID {
		t.Errorf("tool_use %q has no matching result (got %q)", useID, resultID)
	}
	if msgs[3].Role != common.RoleUser || msgs[3].Content[0].Text != "more" {
		t.Errorf("last message = %+v, want user \"more\"", msgs[3])
	}
}

func TestSpawnOverrideReplacesIdentityOnly(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: textTurns("ok")}
	a, _ := spawnParentWithWriter(t, home, client)
	a.Prompt = sysprompt.Prompt{Identity: "parent id", Tools: "T", Append: "A"}
	if _, _, err := a.Spawn(context.Background(), "task", "child id", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if len(client.Requests()) != 1 || client.Requests()[0].System != "child id\n\nT\n\nA" {
		t.Errorf("child system = %q, want %q", client.Requests()[len(client.Requests())-1].System, "child id\n\nT\n\nA")
	}
}

func TestResumeNoOverrideUsesParentPrompt(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: textTurns("a", "b")}
	a, _ := spawnParentWithWriter(t, home, client)
	if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	// The parent prompt changes between runs; the resumed child uses the current one.
	a.Prompt = sysprompt.Prompt{Identity: "parent id", Append: "new rule"}
	if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if len(client.Requests()) != 2 || client.Requests()[1].System != "parent id\n\nnew rule" {
		t.Errorf("resumed system = %q, want %q", client.Requests()[len(client.Requests())-1].System, "parent id\n\nnew rule")
	}
}

func TestResumeKeepsSavedIdentityOverride(t *testing.T) {
	home := t.TempDir()
	client := &llmtest.Client{Turns: textTurns("a", "b")}
	a, _ := spawnParentWithWriter(t, home, client)
	a.Prompt = sysprompt.Prompt{Identity: "parent id", Append: "A"}
	if _, _, err := a.Spawn(context.Background(), "t", "child id", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if len(client.Requests()) != 2 || client.Requests()[1].System != "child id\n\nA" {
		t.Errorf("resumed system = %q, want %q", client.Requests()[len(client.Requests())-1].System, "child id\n\nA")
	}
}
