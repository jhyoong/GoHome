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
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// --- helpers ----------------------------------------------------------------

// oneTextTurnClient returns a fake client that responds with a single text
// message and end_turn. It is used to simulate the child agent completing.
func oneTextTurnClient(text string) *fakeClient {
	return &fakeClient{
		sequences: [][]common.StreamEvent{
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

// --- Task 10.2 tests --------------------------------------------------------

// TestSpawn_BasicChildAnswer verifies the happy path:
//   - Spawn returns (resultText == "child answer", isError false, err nil).
//   - A child JSONL file was created under a.Home.
func TestSpawn_BasicChildAnswer(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("child answer")
	a := buildSpawnParent(t, client, home)

	resultText, isError, err := a.Spawn(context.Background(), "do thing", "", "")
	if err != nil {
		t.Fatalf("Spawn: unexpected error: %v", err)
	}
	if isError {
		t.Errorf("Spawn: isError = true, want false")
	}
	if !strings.HasPrefix(resultText, "child answer"+"\n\n[subagent ") {
		t.Errorf("Spawn: resultText = %q, want %q", resultText, "child answer")
	}

	// Verify a child JSONL exists somewhere under home/sessions.
	var found []string
	err = filepath.Walk(filepath.Join(home, "sessions"), func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(p, ".jsonl") {
			found = append(found, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk sessions: %v", err)
	}
	if len(found) == 0 {
		t.Errorf("expected at least one child JSONL under %s/sessions", home)
	}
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

// TestSpawn_CustomSystemPrompt verifies that a non-empty systemPrompt overrides
// the parent's System when building the child agent.
func TestSpawn_CustomSystemPrompt(t *testing.T) {
	home := t.TempDir()
	// The child client doesn't know what system prompt was used, but we can
	// confirm Spawn doesn't error and uses the override — it's a structural test.
	client := oneTextTurnClient("custom system result")
	a := buildSpawnParent(t, client, home)

	resultText, isError, err := a.Spawn(context.Background(), "task", "specialist system", "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if isError {
		t.Errorf("isError: got true, want false")
	}
	if !strings.HasPrefix(resultText, "custom system result"+"\n\n[subagent ") {
		t.Errorf("resultText: got %q", resultText)
	}
}

// TestSpawn_IncrementingChildIDs verifies that successive Spawn calls generate
// <parentID>-sub-1, <parentID>-sub-2, ... IDs.
func TestSpawn_IncrementingChildIDs(t *testing.T) {
	home := t.TempDir()
	// Two sequential turns for two spawns.
	client := &fakeClient{
		sequences: [][]common.StreamEvent{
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
	var files []string
	_ = filepath.Walk(filepath.Join(home, "sessions"), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".jsonl") {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 2 {
		t.Errorf("expected 2 child JSONL files, got %d: %v", len(files), files)
	}
}

// --- Task 10.3 tests --------------------------------------------------------

// TestSpawn_ParentWriterMarkers verifies that after a successful Spawn, the
// PARENT writer's JSONL contains both a subagent_spawn and a subagent_done line
// with the right childId, and that the child's own JSONL exists with its messages.
func TestSpawn_ParentWriterMarkers(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("child reply")

	g := compileYoloGuard(t)
	fe := &fakeRecorder{}

	// Open a real parent writer.
	parentPath := filepath.Join(home, "parent.jsonl")
	pw, err := session.OpenWriter(parentPath)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}

	parentSess := session.NewSession("parent-sess", home, "model", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(parentSess, pw, client),
		Prompt:   sysprompt.Prompt{Identity: "parent system"},
		Home:     home,
	}

	_, _, err = a.Spawn(context.Background(), "the task", "", "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}

	// Close the parent writer to flush all events before reading.
	if err := pw.Close(); err != nil {
		t.Fatalf("pw.Close: %v", err)
	}

	// Read parent JSONL.
	lines := readJSONLLines(t, parentPath)

	var foundSpawn, foundDone bool
	var spawnChildID, doneChildID string
	for _, m := range lines {
		var typ string
		if err := json.Unmarshal(m["type"], &typ); err != nil {
			continue
		}
		switch typ {
		case "subagent_spawn":
			foundSpawn = true
			if err := json.Unmarshal(m["childId"], &spawnChildID); err != nil {
				t.Errorf("subagent_spawn childId unmarshal: %v", err)
			}
			var task string
			if err := json.Unmarshal(m["task"], &task); err != nil {
				t.Errorf("subagent_spawn task unmarshal: %v", err)
			}
			if task != "the task" {
				t.Errorf("subagent_spawn task: got %q, want %q", task, "the task")
			}
		case "subagent_done":
			foundDone = true
			if err := json.Unmarshal(m["childId"], &doneChildID); err != nil {
				t.Errorf("subagent_done childId unmarshal: %v", err)
			}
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

	// Verify the child JSONL exists and contains a session_start and assistant_message.
	var childFiles []string
	_ = filepath.Walk(filepath.Join(home, "sessions"), func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".jsonl") {
			childFiles = append(childFiles, p)
		}
		return nil
	})
	if len(childFiles) == 0 {
		t.Fatalf("no child JSONL found under %s/sessions", home)
	}

	childLines := readJSONLLines(t, childFiles[0])
	var foundSessionStart, foundAssistant bool
	for _, m := range childLines {
		var typ string
		if err := json.Unmarshal(m["type"], &typ); err != nil {
			continue
		}
		switch typ {
		case "session_start":
			foundSessionStart = true
		case "assistant_message":
			foundAssistant = true
		}
	}
	if !foundSessionStart {
		t.Errorf("child JSONL missing session_start")
	}
	if !foundAssistant {
		t.Errorf("child JSONL missing assistant_message")
	}
}

// TestSpawn_ChildJSONLHasUserMessage verifies that the child JSONL contains a
// user_message event whose content matches the task string passed to Spawn.
// This is the child-side complement of TestSpawn_ParentWriterMarkers.
func TestSpawn_ChildJSONLHasUserMessage(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("done")

	g := compileYoloGuard(t)
	fe := &fakeRecorder{}

	parentSess := session.NewSession("parent", home, "model", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(parentSess, nil, client),
		Prompt:   sysprompt.Prompt{Identity: "sys"},
		Home:     home,
	}

	const wantTask = "specific task text"
	_, _, err := a.Spawn(context.Background(), wantTask, "", "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}

	// Find the child JSONL.
	var childPath string
	_ = filepath.Walk(filepath.Join(home, "sessions"), func(p string, info os.FileInfo, werr error) error {
		if werr == nil && !info.IsDir() && strings.HasSuffix(p, ".jsonl") {
			childPath = p
		}
		return nil
	})
	if childPath == "" {
		t.Fatalf("no child JSONL found")
	}

	lines := readJSONLLines(t, childPath)
	var foundUserMsg bool
	for _, m := range lines {
		var typ string
		if err := json.Unmarshal(m["type"], &typ); err != nil {
			continue
		}
		if typ != "user_message" {
			continue
		}
		foundUserMsg = true
		// Verify the content contains the task text.
		raw, ok := m["content"]
		if !ok {
			t.Errorf("user_message missing content field")
			continue
		}
		if !strings.Contains(string(raw), wantTask) {
			t.Errorf("user_message content does not contain task text %q; got %s", wantTask, string(raw))
		}
	}
	if !foundUserMsg {
		t.Errorf("child JSONL missing user_message event")
	}
}

// TestSpawn_ChildJSONLHasSessionEnd verifies that the child's JSONL file
// contains exactly one session_end event (emitted by Spawn, not by Run).
func TestSpawn_ChildJSONLHasSessionEnd(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("result")

	g := compileYoloGuard(t)
	fe := &fakeRecorder{}

	parentSess := session.NewSession("parent", home, "model", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(parentSess, nil, client),
		Prompt:   sysprompt.Prompt{Identity: "sys"},
		Home:     home,
	}

	_, _, err := a.Spawn(context.Background(), "task", "", "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}

	// Find the child JSONL.
	var childPath string
	_ = filepath.Walk(filepath.Join(home, "sessions"), func(p string, info os.FileInfo, werr error) error {
		if werr == nil && !info.IsDir() && strings.HasSuffix(p, ".jsonl") {
			childPath = p
		}
		return nil
	})
	if childPath == "" {
		t.Fatalf("no child JSONL found under %s/sessions", home)
	}

	lines := readJSONLLines(t, childPath)
	var sessionEndCount int
	var sessionEndReason string
	for _, m := range lines {
		var typ string
		if err := json.Unmarshal(m["type"], &typ); err != nil {
			continue
		}
		if typ == "session_end" {
			sessionEndCount++
			if r, ok := m["reason"]; ok {
				_ = json.Unmarshal(r, &sessionEndReason)
			}
		}
	}
	if sessionEndCount != 1 {
		t.Errorf("child JSONL: got %d session_end events, want exactly 1", sessionEndCount)
	}
	if sessionEndReason != "done" {
		t.Errorf("child JSONL: session_end reason = %q, want %q", sessionEndReason, "done")
	}
}

// TestSpawn_EmitsSessionEndedEvent verifies that after Spawn returns, the
// frontend has received an EventSessionEnded for the child session ID.
func TestSpawn_EmitsSessionEndedEvent(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("done")
	a := buildSpawnParent(t, client, home)
	fe := a.Frontend.(*fakeRecorder)

	_, _, err := a.Spawn(context.Background(), "task", "", "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}

	var found bool
	var sessionID string
	for _, ev := range fe.events {
		if ev.Kind == EventSessionEnded {
			found = true
			sessionID = ev.SessionID
			break
		}
	}
	if !found {
		t.Fatalf("no EventSessionEnded found in frontend events; got kinds: %v", eventKinds(fe.events))
	}
	if sessionID != "parent-sess-sub-1" {
		t.Errorf("EventSessionEnded.SessionID = %q, want %q", sessionID, "parent-sess-sub-1")
	}
}

// TestSpawn_EmitsSessionEndedOnCancel verifies that EventSessionEnded fires
// for the child session even when the context is cancelled mid-run.
func TestSpawn_EmitsSessionEndedOnCancel(t *testing.T) {
	home := t.TempDir()

	bgCtx, bgCancel := context.WithCancel(context.Background())
	t.Cleanup(bgCancel)
	client := &blockingClient{firstDelta: "partial", bgCtx: bgCtx}

	wl, err := guardCompileEmpty(t)
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}
	g := guardNewYolo(wl)
	fe := &fakeRecorder{}

	parentSess := session.NewSession("parent", home, "model", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(parentSess, nil, client),
		Prompt:   sysprompt.Prompt{Identity: "system"},
		Home:     home,
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	_, _, err = a.Spawn(ctx, "task that hangs", "", "")
	if err == nil {
		t.Fatal("Spawn: expected error from cancelled context, got nil")
	}

	var found bool
	for _, ev := range fe.events {
		if ev.Kind == EventSessionEnded && ev.SessionID == "parent-sub-1" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("no EventSessionEnded for parent-sub-1 after cancel; got kinds: %v", eventKinds(fe.events))
	}
}

// --- EndReason tests ---------------------------------------------------------

// TestSpawn_EndReasonDone verifies that EventSessionEnded carries EndReason
// "done" when the child agent completes normally.
func TestSpawn_EndReasonDone(t *testing.T) {
	home := t.TempDir()
	client := oneTextTurnClient("answer")
	a := buildSpawnParent(t, client, home)
	fe := a.Frontend.(*fakeRecorder)

	_, _, err := a.Spawn(context.Background(), "task", "", "")
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}

	for _, ev := range fe.events {
		if ev.Kind == EventSessionEnded {
			if ev.EndReason != "done" {
				t.Errorf("EndReason = %q, want %q", ev.EndReason, "done")
			}
			return
		}
	}
	t.Fatal("no EventSessionEnded found")
}

// TestSpawn_EndReasonCancelled verifies that EventSessionEnded carries
// EndReason "cancelled" when the context is cancelled during the child run.
func TestSpawn_EndReasonCancelled(t *testing.T) {
	home := t.TempDir()
	bgCtx, bgCancel := context.WithCancel(context.Background())
	t.Cleanup(bgCancel)
	client := &blockingClient{firstDelta: "partial", bgCtx: bgCtx}

	wl, err := guardCompileEmpty(t)
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}
	g := guardNewYolo(wl)
	fe := &fakeRecorder{}

	parentSess := session.NewSession("parent", home, "model", "anthropic")
	a := &Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    NewSessionState(parentSess, nil, client),
		Prompt:   sysprompt.Prompt{Identity: "system"},
		Home:     home,
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	_, _, _ = a.Spawn(ctx, "task", "", "")

	for _, ev := range fe.events {
		if ev.Kind == EventSessionEnded && ev.SessionID == "parent-sub-1" {
			if ev.EndReason != "cancelled" {
				t.Errorf("EndReason = %q, want %q", ev.EndReason, "cancelled")
			}
			return
		}
	}
	t.Fatal("no EventSessionEnded found for parent-sub-1")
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

// TestSpawn_ChildIDsUniqueAcrossAgents reproduces audit item D2: two agents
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

	if client.callCount != 1 {
		t.Errorf("Stream call count = %d, want 1 (child must not act on the steer)", client.callCount)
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

// TestSpawn_SkipsChildIDOnDisk reproduces item 30: a child file written before
// a crash, with no subagent_spawn marker in the parent, must not be reused.
func TestSpawn_SkipsChildIDOnDisk(t *testing.T) {
	home := t.TempDir()
	path := session.SessionPath(home, home, "parent-sess-sub-1", time.Now().UTC())
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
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
	client := &fakeClient{sequences: [][]common.StreamEvent{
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
	if client.callCount != 2 {
		t.Errorf("Stream call count = %d, want 2 (child must act on its steer)", client.callCount)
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
	for _, ev := range fe.events {
		if ev.Kind == EventSteerDelivered {
			t.Errorf("late steer reported as delivered: %q", ev.SteerText)
		}
	}
}

// --- stop and error results --------------------------------------------------

// failSecondClient replays the first sequence, then fails every later Stream call.
type failSecondClient struct {
	first []common.StreamEvent
	calls int
}

func (c *failSecondClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	c.calls++
	if c.calls > 1 {
		return nil, errors.New("boom")
	}
	ch := make(chan common.StreamEvent, len(c.first))
	for _, ev := range c.first {
		ch <- ev
	}
	close(ch)
	return ch, nil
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
	client := &fakeClient{sequences: [][]common.StreamEvent{parentTurn1, shellCallTurn("working on it"), parentTurn2}}
	fe := &fakeRecorder{approvalFunc: func(_ context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
		if req.Tool == "subagent" {
			return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
		}
		return guard.ApprovalDecision{Outcome: guard.Deny}, nil
	}}
	a := spawnAgentWith(t, client, fe, compileDenyGuard(t, fe))
	a.Tools.Register(tools.NewSubagentTool(a))
	sess := a.State.Session()
	sess.History = []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "hi"}}}}

	if err := a.Run(context.Background(), sess); err != nil {
		t.Fatalf("parent Run: %v", err)
	}
	if client.callCount != 3 {
		t.Errorf("Stream calls = %d, want 3 (parent continued)", client.callCount)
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
	client := &failSecondClient{first: shellCallTurn("partial findings")}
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

func TestSpawnEndReasons(t *testing.T) {
	cases := []struct {
		name   string
		reason string
		setup  func(t *testing.T) (*Agent, *fakeRecorder)
	}{
		{"stopped", "stopped", func(t *testing.T) (*Agent, *fakeRecorder) {
			fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.Deny}}
			client := &fakeClient{sequences: [][]common.StreamEvent{shellCallTurn("working on it")}}
			return spawnAgentWith(t, client, fe, compileDenyGuard(t, fe)), fe
		}},
		{"error", "error", func(t *testing.T) (*Agent, *fakeRecorder) {
			fe := &fakeRecorder{}
			client := &failSecondClient{first: shellCallTurn("x")}
			return spawnAgentWith(t, client, fe, compileYoloGuard(t)), fe
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, fe := tc.setup(t)
			if _, _, err := a.Spawn(context.Background(), "task", "", ""); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			found := false
			for _, ev := range fe.events {
				if ev.Kind == EventSessionEnded {
					found = true
					if ev.EndReason != tc.reason {
						t.Errorf("event EndReason = %q, want %q", ev.EndReason, tc.reason)
					}
				}
			}
			if !found {
				t.Fatal("no EventSessionEnded")
			}
			var file string
			_ = filepath.Walk(filepath.Join(a.Home, "sessions"), func(p string, info os.FileInfo, _ error) error {
				if info != nil && strings.HasSuffix(p, ".jsonl") {
					file = p
				}
				return nil
			})
			lines := readJSONLLines(t, file)
			last := lines[len(lines)-1]
			var reason string
			var typ string
			_ = json.Unmarshal(last["type"], &typ)
			_ = json.Unmarshal(last["reason"], &reason)
			if typ != "session_end" || reason != tc.reason {
				t.Errorf("last line type=%q reason=%q, want session_end/%q (%v)", typ, reason, tc.reason, last)
			}
		})
	}
}

// --- resume -----------------------------------------------------------------

// spawnParentWithWriter builds a parent agent with a real parent writer and
// a client that records the system prompt and messages of every request.
func spawnParentWithWriter(t *testing.T, home string, client *capturingClient) (*Agent, string) {
	t.Helper()
	parentPath := filepath.Join(home, "parent.jsonl")
	pw, err := session.OpenWriter(parentPath)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	t.Cleanup(func() { _ = pw.Close() })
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
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: textTurns("first answer", "second answer")},
		onStream:   func(r common.Request) { reqs = append(reqs, r) },
	}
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

	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	if reqs[1].System != "be brief" {
		t.Errorf("resumed system prompt = %q, want %q", reqs[1].System, "be brief")
	}
	msgs := reqs[1].Messages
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

func TestSpawnResumeDefaultSystemPrompt(t *testing.T) {
	home := t.TempDir()
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: textTurns("a", "b")},
		onStream:   func(r common.Request) { reqs = append(reqs, r) },
	}
	a, _ := spawnParentWithWriter(t, home, client)
	if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if len(reqs) != 2 || reqs[1].System != "parent system" {
		t.Errorf("resumed system = %q, want parent system", reqs[len(reqs)-1].System)
	}
}

func TestSpawnResumeUnknownID(t *testing.T) {
	home := t.TempDir()
	client := &fakeClient{sequences: textTurns("other child")}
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
	home := t.TempDir()
	client := &capturingClient{fakeClient: &fakeClient{sequences: textTurns("a", "b")}}
	a, _ := spawnParentWithWriter(t, home, client)
	if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	ms := a.State.ModelSettings()
	ms.Name, ms.ConfigName = "model-2", "openai"
	a.State.SetModelSettings(ms)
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
	if model != "model-2" || cfg != "openai" {
		t.Errorf("model_change = %q/%q, want model-2/openai", model, cfg)
	}
	if changes != 1 {
		t.Errorf("%d model_change lines, want 1", changes)
	}
	child, _ := session.Load(children[0].Path)
	if child.Model != "model-2" {
		t.Errorf("loaded child model = %q", child.Model)
	}
}

func TestSpawnResumeSameModelNoModelChange(t *testing.T) {
	home := t.TempDir()
	client := &capturingClient{fakeClient: &fakeClient{sequences: textTurns("a", "b")}}
	a, _ := spawnParentWithWriter(t, home, client)
	if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	children, _ := session.ListChildren(home, home, "parent-sess")
	for _, typ := range lineTypes(readJSONLLines(t, children[0].Path)) {
		if typ == "model_change" {
			t.Error("model_change written although the model did not change")
		}
	}
}

// alwaysFailClient fails every Stream call.
type alwaysFailClient struct{}

func (alwaysFailClient) Stream(context.Context, common.Request) (<-chan common.StreamEvent, error) {
	return nil, errors.New("boom")
}

func TestSpawnResumeFailureIgnoresEarlierRun(t *testing.T) {
	cases := []struct {
		name   string
		client common.Client
	}{
		{"earlier run answered", &failSecondClient{first: []common.StreamEvent{
			{Kind: common.EventTextDelta, TextDelta: "first answer"},
			{Kind: common.EventTurnDone, StopReason: "end_turn"},
		}}},
		{"earlier run failed", alwaysFailClient{}},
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
	client := &fakeClient{sequences: [][]common.StreamEvent{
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
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: [][]common.StreamEvent{
			shellCallTurn("working on it"),
			{{Kind: common.EventTextDelta, TextDelta: "resumed reply"}, {Kind: common.EventTurnDone, StopReason: "end_turn"}},
		}},
		onStream: func(r common.Request) { reqs = append(reqs, r) },
	}
	fe := &fakeRecorder{approval: guard.ApprovalDecision{Outcome: guard.Deny}}
	a := spawnAgentWith(t, client, fe, compileDenyGuard(t, fe))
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
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	msgs := reqs[1].Messages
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
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: textTurns("ok")},
		onStream:   func(r common.Request) { reqs = append(reqs, r) },
	}
	a, _ := spawnParentWithWriter(t, home, client)
	a.Prompt = sysprompt.Prompt{Identity: "parent id", Tools: "T", Append: "A"}
	if _, _, err := a.Spawn(context.Background(), "task", "child id", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if len(reqs) != 1 || reqs[0].System != "child id\n\nT\n\nA" {
		t.Errorf("child system = %q, want %q", reqs[len(reqs)-1].System, "child id\n\nT\n\nA")
	}
}

func TestResumeNoOverrideUsesParentPrompt(t *testing.T) {
	home := t.TempDir()
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: textTurns("a", "b")},
		onStream:   func(r common.Request) { reqs = append(reqs, r) },
	}
	a, _ := spawnParentWithWriter(t, home, client)
	if _, _, err := a.Spawn(context.Background(), "t", "", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	// The parent prompt changes between runs; the resumed child uses the current one.
	a.Prompt = sysprompt.Prompt{Identity: "parent id", Append: "new rule"}
	if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if len(reqs) != 2 || reqs[1].System != "parent id\n\nnew rule" {
		t.Errorf("resumed system = %q, want %q", reqs[len(reqs)-1].System, "parent id\n\nnew rule")
	}
}

func TestResumeKeepsSavedIdentityOverride(t *testing.T) {
	home := t.TempDir()
	var reqs []common.Request
	client := &capturingClient{
		fakeClient: &fakeClient{sequences: textTurns("a", "b")},
		onStream:   func(r common.Request) { reqs = append(reqs, r) },
	}
	a, _ := spawnParentWithWriter(t, home, client)
	a.Prompt = sysprompt.Prompt{Identity: "parent id", Append: "A"}
	if _, _, err := a.Spawn(context.Background(), "t", "child id", ""); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if _, _, err := a.Spawn(context.Background(), "more", "", "parent-sess-sub-1"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if len(reqs) != 2 || reqs[1].System != "child id\n\nA" {
		t.Errorf("resumed system = %q, want %q", reqs[len(reqs)-1].System, "child id\n\nA")
	}
}
