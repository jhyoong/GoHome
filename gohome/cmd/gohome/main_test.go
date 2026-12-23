package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// waitFor polls cond every few milliseconds until it is true. It fails the
// test with "timed out waiting for <what>" after five seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// blockingClient returns a client that sends one delta and then keeps the
// stream open until the test ends.
func blockingClient(t *testing.T) common.Client {
	t.Helper()
	c, _ := llmtest.Blocking(t)
	return c
}

// turnEnd is a stream event that ends a turn with the given stop reason.
func turnEnd(stop string) common.StreamEvent {
	return common.StreamEvent{Kind: common.EventTurnDone, StopReason: stop}
}

// recorderFrontend captures events and delivers input from a channel.
type recorderFrontend struct {
	mu     sync.Mutex
	events []agent.Event
	input  chan agent.UserInput
}

func (r *recorderFrontend) Emit(sessionID string, ev agent.Event) {
	ev.SessionID = sessionID
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

// count returns how many events of the given kind were emitted.
func (r *recorderFrontend) count(kind agent.EventKind) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, ev := range r.events {
		if ev.Kind == kind {
			n++
		}
	}
	return n
}

// total returns how many events were emitted.
func (r *recorderFrontend) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func (r *recorderFrontend) RequestApproval(ctx context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	<-ctx.Done()
	return guard.ApprovalDecision{Outcome: guard.Deny}, ctx.Err()
}

func (r *recorderFrontend) AwaitUserInput(ctx context.Context) (agent.UserInput, error) {
	select {
	case in := <-r.input:
		return in, nil
	case <-ctx.Done():
		return agent.UserInput{}, ctx.Err()
	}
}

func (r *recorderFrontend) SteerCh() <-chan string {
	return nil
}

// testLoop is an input loop running on its own goroutine over a fresh session
// "current" with a real writer in a temp dir.
type testLoop struct {
	state  *agent.SessionState
	sess   *session.Session
	writer *session.Writer
	path   string // the file of writer
	loop   *inputLoop
	cancel context.CancelFunc
	done   chan struct{}
}

// startLoop starts the input loop for fe and client. The loop is stopped and
// the writer closed when the test ends.
func startLoop(t *testing.T, fe interface {
	agent.Frontend
	guard.Frontend
}, client common.Client) *testLoop {
	t.Helper()
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}
	sess := session.NewSession("current", t.TempDir(), "model", "ep")
	path := filepath.Join(t.TempDir(), "test.jsonl")
	writer := sessiontest.OpenWriter(t, path)
	state := agent.NewSessionState(sess, writer, client)
	a := &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    guard.NewGuard(wl, fe, nil),
		Frontend: fe,
		State:    state,
		Prompt:   sysprompt.Prompt{Identity: "test"},
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &testLoop{state: state, sess: sess, writer: writer, path: path, loop: &inputLoop{a: a, fe: fe}, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(l.done)
		l.loop.run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-l.done
	})
	return l
}

// stop cancels the process context and waits for the loop to exit.
func (l *testLoop) stop(t *testing.T) {
	t.Helper()
	l.cancel()
	select {
	case <-l.done:
	case <-time.After(2 * time.Second):
		t.Fatal("the input loop did not exit after process context cancel")
	}
}

func TestRunLoop_CancelMidTurn(t *testing.T) {
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, blockingClient(t))

	// Send user input to start a turn.
	fe.input <- agent.UserInput{Text: "hello"}
	waitFor(t, "the first event", func() bool { return fe.total() > 0 })

	// Verify the run has a cancel func.
	l.loop.mu.Lock()
	if l.loop.cancel == nil {
		t.Fatal("cancel should be set while the run is in flight")
	}
	l.loop.mu.Unlock()
	// Cancel the run (simulating the CancelSession callback).
	l.loop.cancelRun()

	// The input loop must not exit: only the per-turn context was cancelled.
	waitFor(t, "the cancelled run to finish", func() bool { return fe.count(agent.EventRunDone) == 1 })
	select {
	case <-l.done:
		t.Fatal("the input loop exited — it should continue after a per-turn cancel")
	case <-time.After(50 * time.Millisecond):
	}

	l.loop.mu.Lock()
	if l.loop.cancel != nil {
		t.Error("cancel should be nil after the run completes")
	}
	l.loop.mu.Unlock()

	// Verify frontend saw a cancelled turn_done.
	fe.mu.Lock()
	var sawCancelledDone bool
	for _, ev := range fe.events {
		if ev.Kind == agent.EventTurnDone && ev.StopReason == "cancelled" {
			sawCancelledDone = true
		}
	}
	fe.mu.Unlock()
	if !sawCancelledDone {
		t.Error("frontend did not receive EventTurnDone with StopReason 'cancelled'")
	}

	l.stop(t)
}

func TestConcurrentSwapAndRun(t *testing.T) {
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, blockingClient(t))

	// Start a turn and wait for it to be in flight.
	fe.input <- agent.UserInput{Text: "hello"}
	waitFor(t, "the first event", func() bool { return fe.total() > 0 })

	// Queue a swap while the turn is in flight.
	newSess := session.NewSession("swapped", t.TempDir(), "model", "ep")
	newWriterPath := filepath.Join(t.TempDir(), "swapped.jsonl")

	err := l.state.Swap("new swapped", agent.SwapTarget{Session: newSess, Path: newWriterPath})
	if err != nil {
		t.Fatalf("swap error: %v", err)
	}

	// Session should still be the original while turn is in flight.
	if l.state.Session().ID != "current" {
		t.Errorf("session = %q, want current (swap is queued)", l.state.Session().ID)
	}

	// Cancel the turn to let it finish. DrainPending then runs the swap and
	// the frontend gets EventSessionSwapped.
	l.loop.cancelRun()
	waitFor(t, "EventSessionSwapped", func() bool { return fe.count(agent.EventSessionSwapped) == 1 })
	t.Cleanup(func() { _ = l.state.Writer().Close() })

	if l.state.Session().ID != "swapped" {
		t.Errorf("session = %q, want swapped (drain should have run)", l.state.Session().ID)
	}
	fe.mu.Lock()
	var sawSwapped bool
	for _, ev := range fe.events {
		if ev.Kind == agent.EventSessionSwapped && ev.SessionID == "swapped" {
			sawSwapped = true
		}
	}
	fe.mu.Unlock()
	if !sawSwapped {
		t.Error("frontend did not receive EventSessionSwapped for the swapped session")
	}

	l.stop(t)
}

func TestSetupLogging_OwnerOnlyPerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits not meaningful on Windows")
	}
	home := filepath.Join(t.TempDir(), ".gohome")
	f, err := setupLogging(home)
	if err != nil {
		t.Fatalf("setupLogging: %v", err)
	}
	defer func() { _ = f.Close() }()
	for _, d := range []string{home, filepath.Join(home, "logs")} {
		st, err := os.Stat(d)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != 0o700 {
			t.Errorf("%s mode = %o, want 700", d, got)
		}
	}
	st, err := os.Stat(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o600 {
		t.Errorf("log file mode = %o, want 600", got)
	}
}

func TestSetupLogging_KeepsExistingDirPerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits not meaningful on Windows")
	}
	home := filepath.Join(t.TempDir(), ".gohome")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := setupLogging(home)
	if err != nil {
		t.Fatalf("setupLogging: %v", err)
	}
	defer func() { _ = f.Close() }()
	st, _ := os.Stat(home)
	if got := st.Mode().Perm(); got != 0o755 {
		t.Errorf("existing dir mode changed to %o", got)
	}
}

// writeSession writes a session file with one user message, then events, and
// returns its path.
func writeSession(t *testing.T, home, cwd string, start session.SessionStart, text string, events ...any) string {
	t.Helper()
	path := session.SessionPath(home, cwd, start.ID, start.StartedAt)
	w := sessiontest.OpenWriter(t, path)
	w.Emit(start)
	w.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: text}}})
	for _, ev := range events {
		w.Emit(ev)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return path
}

// TestFindSaved_SkipsChildAndLoadsChildren checks that the
// child starts after its parent, but --resume must pick the parent, and the
// parent's children must load for display.
func TestFindSaved_SkipsChildAndLoadsChildren(t *testing.T) {
	home := t.TempDir()
	cwd := "/home/user/proj"
	now := time.Now().UTC()
	writeSession(t, home, cwd, session.SessionStart{ID: "p1", CWD: cwd, StartedAt: now.Add(-time.Minute)}, "parent")
	writeSession(t, home, cwd, session.SessionStart{ID: "p1-sub-1", ParentID: "p1", CWD: cwd, Depth: 1, StartedAt: now}, "child")

	path, err := findSaved(home, cwd, "")
	if err != nil {
		t.Fatalf("findSaved: %v", err)
	}
	sess, err := session.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if sess.ID != "p1" {
		t.Fatalf("findSaved picked %s, want p1", sess.ID)
	}
	children := loadChildren(home, cwd, sess.ID)
	if len(children) != 1 || children[0].ID != "p1-sub-1" {
		t.Fatalf("loadChildren = %v, want [p1-sub-1]", children)
	}
}

func TestRunLoop_WriteFailureIsNoticeOnce(t *testing.T) {
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventTextDelta, TextDelta: "ok"}, turnEnd("end_turn"),
	}})

	// An unknown event type makes the background writer record an error.
	l.writer.Emit(42)
	waitFor(t, "the writer error", func() bool { return l.writer.Err() != nil })

	// Two runs on the same writer: the notice must appear once.
	for run := 1; run <= 2; run++ {
		fe.input <- agent.UserInput{Text: "hello"}
		waitFor(t, "the run to finish", func() bool { return fe.count(agent.EventRunDone) >= run })
	}
	l.stop(t)

	fe.mu.Lock()
	defer fe.mu.Unlock()
	notices := 0
	for _, ev := range fe.events {
		if ev.Kind == agent.EventError {
			t.Errorf("got EventError %v; write failure must be a notice", ev.Err)
		}
		if ev.Kind == agent.EventNotice && strings.Contains(ev.Notice, "session not saved") {
			notices++
		}
	}
	if notices != 1 {
		t.Errorf("session not saved notices = %d, want 1", notices)
	}
}

// denyFrontend denies every approval after calling onApproval.
type denyFrontend struct {
	recorderFrontend
	onApproval func()
}

func (d *denyFrontend) RequestApproval(_ context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	d.onApproval()
	return guard.ApprovalDecision{Outcome: guard.Deny}, nil
}

// TestRunLoop_DeniedRunAppliesPendingSwap verifies that a session swap
// queued during a run is applied when the run ends with a tool denial.
func TestRunLoop_DeniedRunAppliesPendingSwap(t *testing.T) {
	newSess := session.NewSession("swapped", t.TempDir(), "model", "ep")
	newWriterPath := filepath.Join(t.TempDir(), "swapped.jsonl")
	fe := &denyFrontend{recorderFrontend: recorderFrontend{input: make(chan agent.UserInput, 1)}}
	var l *testLoop
	fe.onApproval = func() {
		// The agent is busy here, so the swap is queued.
		_ = l.state.Swap("new swapped", agent.SwapTarget{Session: newSess, Path: newWriterPath})
	}
	// Every request asks for one shell call, which the frontend denies.
	l = startLoop(t, fe, &llmtest.Client{Events: []common.StreamEvent{
		{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{}`}, turnEnd("tool_use"),
	}})
	t.Cleanup(func() { _ = l.state.Writer().Close() })

	fe.input <- agent.UserInput{Text: "hello"}
	waitFor(t, "the pending swap to apply after a denied run", func() bool { return l.state.Session().ID == "swapped" })
	l.stop(t)
}

// newTurnEndClient answers each request with a clean turn end.
func newTurnEndClient() *llmtest.Client {
	return &llmtest.Client{Events: []common.StreamEvent{turnEnd("end_turn")}}
}

// TestApplyModelConfig_DefaultsAndCurrentModel applies a config with no
// maxTokens, thinking or thinkingBudget to a resumed session saved with an
// old model. maxTokens gets the startup default, thinking is adaptive, and the
// turn sends the new model.
func TestApplyModelConfig_DefaultsAndCurrentModel(t *testing.T) {
	sess := session.NewSession("resumed", t.TempDir(), "old-model", "old-cfg")
	state := agent.NewSessionState(sess, nil, nil)
	client := newTurnEndClient()

	err := applyModelConfig(state, "fast", config.ModelConfig{ModelName: "new-model", ContextWindow: 32000}, client)
	if err != nil {
		t.Fatalf("applyModelConfig: %v", err)
	}

	if got := state.ModelSettings().ContextWindow; got != 32000 {
		t.Errorf("ModelSettings.ContextWindow = %d, want 32000 (used for compaction)", got)
	}
	ms := state.ModelSettings()
	if ms.MaxTokens != config.DefaultMaxTokens {
		t.Errorf("MaxTokens = %d, want %d", ms.MaxTokens, config.DefaultMaxTokens)
	}
	if ms.Thinking != common.ThinkingModeAdaptive || ms.ThinkingBudget != 0 {
		t.Errorf("thinking = %q/%d, want adaptive/0", ms.Thinking, ms.ThinkingBudget)
	}
	if sess.Model != "new-model" || sess.ModelConfig != "fast" {
		t.Errorf("session model = %q/%q, want new-model/fast", sess.Model, sess.ModelConfig)
	}

	a := &agent.Agent{Tools: tools.NewRegistry(), Frontend: &recorderFrontend{}, State: state}
	if _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	req := client.Last()
	if req.Model != "new-model" {
		t.Errorf("request model = %q, want new-model", req.Model)
	}
	if req.MaxTokens != config.DefaultMaxTokens || req.Thinking != common.ThinkingModeAdaptive {
		t.Errorf("request limits = %d/%q, want %d/adaptive", req.MaxTokens, req.Thinking,
			config.DefaultMaxTokens)
	}
}

// TestApplyModelConfig_BudgetMode sends the configured budget and effort.
func TestApplyModelConfig_BudgetMode(t *testing.T) {
	sess := session.NewSession("s", t.TempDir(), "m", "c")
	state := agent.NewSessionState(sess, nil, nil)
	cfg := config.ModelConfig{ModelName: "m", MaxTokens: 8192, ThinkingBudget: 4096, ReasoningEffort: "high", ContextWindow: 32000}

	if err := applyModelConfig(state, "c", cfg, newTurnEndClient()); err != nil {
		t.Fatalf("applyModelConfig: %v", err)
	}
	ms := state.ModelSettings()
	if ms.Thinking != common.ThinkingModeBudget || ms.ThinkingBudget != 4096 || ms.ReasoningEffort != "high" {
		t.Errorf("settings = %q/%d/%q, want budget/4096/high", ms.Thinking, ms.ThinkingBudget, ms.ReasoningEffort)
	}
}

// TestApplyModelConfig_InvalidBudgetKeepsCurrentModel rejects a budget that
// does not fit below maxTokens and leaves the active model unchanged. This is
// the path /model uses.
func TestApplyModelConfig_InvalidBudgetKeepsCurrentModel(t *testing.T) {
	sess := session.NewSession("s", t.TempDir(), "old-model", "old")
	state := agent.NewSessionState(sess, nil, nil)
	oldClient := newTurnEndClient()
	if err := applyModelConfig(state, "old", config.ModelConfig{ModelName: "old-model", ContextWindow: 32000}, oldClient); err != nil {
		t.Fatalf("applyModelConfig old: %v", err)
	}

	bad := config.ModelConfig{Wire: config.WireAnthropic, ModelName: "new-model", Thinking: "budget", ThinkingBudget: 8192, MaxTokens: 4096, ContextWindow: 32000}
	err := applyModelConfig(state, "bad", bad, newTurnEndClient())
	if err == nil {
		t.Fatal("expected error for budget >= maxTokens")
	}
	if !strings.Contains(err.Error(), `"bad"`) {
		t.Errorf("error %q should name the model config", err)
	}
	if ms := state.ModelSettings(); ms.ConfigName != "old" || ms.Name != "old-model" {
		t.Errorf("model settings changed to %q/%q, want old/old-model", ms.ConfigName, ms.Name)
	}
	if c, _ := state.ClientAndModel(); c != oldClient {
		t.Error("client changed after a rejected config")
	}
}

// TestCloseWriter checks that a write failure still queued at shutdown is
// reported, not lost, and that a clean close prints nothing.
func TestCloseWriter(t *testing.T) {
	cases := []struct {
		name string
		ev   any // an unknown event type makes the background writer record an error
		want string
	}{
		{"write failure", 42, "session not saved"},
		{"clean close", session.SessionEnd{Reason: "test"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := sessiontest.OpenWriter(t, filepath.Join(t.TempDir(), "s.jsonl"))
			w.Emit(c.ev)
			var stderr strings.Builder
			closeWriter(w, &stderr)
			if c.want == "" && stderr.Len() != 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if !strings.Contains(stderr.String(), c.want) {
				t.Errorf("stderr = %q, want %q", stderr.String(), c.want)
			}
		})
	}
}

func TestMaskAPIKeys(t *testing.T) {
	in := config.Settings{ModelConfig: map[string]config.ModelConfig{
		"lit": {APIKey: "sk-secret", ModelName: "m1"},
		"env": {APIKeyEnv: "MY_KEY", ModelName: "m2"},
	}}
	out := maskAPIKeys(in)
	if got := out.ModelConfig["lit"].APIKey; got != maskedAPIKey {
		t.Errorf("lit apiKey = %q, want %q", got, maskedAPIKey)
	}
	if got := out.ModelConfig["env"]; got.APIKey != "" || got.APIKeyEnv != "MY_KEY" {
		t.Errorf("env entry changed: %+v", got)
	}
	if in.ModelConfig["lit"].APIKey != "sk-secret" {
		t.Error("input settings were modified")
	}
}

func TestCompactConfig_Defaults(t *testing.T) {
	got := compactConfig(config.Settings{AutoCompact: true, AutoCompactPrompt: "p"}.WithDefaults())
	want := agent.CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: config.DefaultAutoCompactPct,
		Leftover: config.DefaultAutoCompactLeftover, Prompt: "p"}
	if got != want {
		t.Errorf("compactConfig = %+v, want %+v", got, want)
	}
}

// TestRunLoop_Compact checks that an input with Compact set runs
// CompactNow: it is not added to the history as a user message, and the
// frontend gets a notice and RunDone.
func TestRunLoop_Compact(t *testing.T) {
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, blockingClient(t))

	fe.input <- agent.UserInput{Compact: true}
	waitFor(t, "RunDone", func() bool { return fe.count(agent.EventRunDone) == 1 })
	l.stop(t)

	var notices []string
	fe.mu.Lock()
	for _, ev := range fe.events {
		if ev.Kind == agent.EventNotice {
			notices = append(notices, ev.Notice)
		}
	}
	fe.mu.Unlock()
	if len(notices) != 1 || !strings.HasPrefix(notices[0], "Nothing to compact") {
		t.Errorf("notices = %q, want one 'Nothing to compact' notice", notices)
	}
	if len(l.sess.History) != 0 {
		t.Errorf("history = %+v, want empty (the request is not a user message)", l.sess.History)
	}
}

// A message whose text is the old /compact marker is plain user text: only
// UserInput.Compact runs a compaction.
func TestRunLoop_CompactMarkerTextIsSent(t *testing.T) {
	fe := &recorderFrontend{input: make(chan agent.UserInput, 1)}
	l := startLoop(t, fe, newTurnEndClient())

	fe.input <- agent.UserInput{Text: "\x00/compact"}
	waitFor(t, "RunDone", func() bool { return fe.count(agent.EventRunDone) == 1 })
	l.stop(t)

	if len(l.sess.History) == 0 || l.sess.History[0].Role != common.RoleUser || l.sess.History[0].Content[0].Text != "\x00/compact" {
		t.Errorf("history = %+v, want the text as a user message", l.sess.History)
	}
}

// badWriterPath returns a path whose parent is a file, so OpenWriter fails.
func badWriterPath(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(blocker, "s.jsonl")
}

// TestNewAndResumeSession runs /new and then /resume of the first session:
// the new file starts with session_start and is recorded as created, and a
// resume appends to the resumed session's own file.
func TestNewAndResumeSession(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	firstPath := filepath.Join(t.TempDir(), "first.jsonl")
	w := sessiontest.OpenWriter(t, firstPath)
	first := session.NewSession("first", cwd, "model", "ep")
	w.Emit(first.StartEvent())
	state := agent.NewSessionState(first, w, nil)
	t.Cleanup(func() { _ = state.SessionLock().Release() })
	created := &createdFiles{}

	id, err := newSession(state, home, cwd, created)
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	if got := state.Session().ID; got != id {
		t.Errorf("session = %q, want the new session %q", got, id)
	}
	if len(created.paths) != 1 {
		t.Fatalf("created = %v, want the new file", created.paths)
	}
	newWriter := state.Writer()

	if _, _, err := resumeSession(state, home, cwd, session.Listing{ID: "first", Path: firstPath}); err != nil {
		t.Fatalf("resumeSession: %v", err)
	}
	if got := state.Session().ID; got != "first" {
		t.Errorf("session = %q, want first", got)
	}
	state.Writer().Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "back again"}}})
	if err := state.Writer().Close(); err != nil {
		t.Fatal(err)
	}
	if newWriter == state.Writer() {
		t.Fatal("resume kept the writer of the new session")
	}
	newData, err := os.ReadFile(created.paths[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(newData), `"type":"session_start"`) || !strings.Contains(string(newData), `"reason":"switch"`) {
		t.Errorf("new session file:\n%s", newData)
	}
	firstData, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(firstData), "back again") {
		t.Errorf("resumed file has no new message:\n%s", firstData)
	}
}

// A queued swap that fails must tell the user and point the TUI back at the
// session still in use.
func TestDrainPendingSwap_FailureNotice(t *testing.T) {
	sess := session.NewSession("current", t.TempDir(), "model", "ep")
	writer := sessiontest.OpenWriter(t, filepath.Join(t.TempDir(), "s.jsonl"))
	state := agent.NewSessionState(sess, writer, nil)
	fe := &recorderFrontend{}
	a := &agent.Agent{State: state, Frontend: fe}

	state.MarkBusy()
	other := session.NewSession("other", t.TempDir(), "model", "ep")
	if err := state.Swap("new other", agent.SwapTarget{Session: other, Path: badWriterPath(t), New: true}); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	state.MarkIdle()
	drainPendingSwap(a, fe)

	if got := state.Session().ID; got != "current" {
		t.Fatalf("session = %q, want current", got)
	}
	var swappedBack, notice bool
	for _, ev := range fe.events {
		if ev.Kind == agent.EventSessionSwapped && ev.SessionID == "current" {
			swappedBack = true
		}
		if ev.Kind == agent.EventNotice && strings.Contains(ev.Notice, "session switch (new other) failed") {
			notice = true
		}
	}
	if !swappedBack || !notice {
		t.Errorf("events = %+v, want swap back to current and a failure notice", fe.events)
	}
}

func TestSystemPromptAppend(t *testing.T) {
	extra := "Run go vet first."
	s := config.Settings{SystemPrompt: &config.SystemPromptConfig{Append: &extra}}
	prompt, _ := systemPrompt(s, "/work", nil)
	got := prompt.Text()
	want := sysprompt.Build(nil, agent.EnvBlock("/work"), sysprompt.Skills{}).Text() + "\n\n" + extra
	if got != want {
		t.Errorf("systemPrompt = %q, want %q", got, want)
	}
}

func writeCfg(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	brokenGlobal = `{"systemPrompt": "old", "modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}, "defaultModel": "a"}`
	goodGlobal   = `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}, "defaultModel": "a"}`
)

func TestStartupPlan(t *testing.T) {
	cases := []struct {
		name     string
		global   string
		project  string // "" means no project file
		model    string
		headless bool

		// wantErr is a substring of the error; "" with fails set means any error.
		fails   bool
		wantErr string

		repair         bool // the global file is broken and needs the wizard
		projectSkipped bool // the project file is broken and was skipped
		shellTimeout   int  // 0 means not checked
	}{
		{name: "ok", global: goodGlobal},
		{name: "repair interactive", global: brokenGlobal, project: `{"shellTimeoutMs": 7}`, repair: true, shellTimeout: 7},
		{name: "broken global headless hint", global: brokenGlobal, headless: true, fails: true,
			wantErr: "run gohome in a terminal to repair it with the setup wizard"},
		{name: "project bad JSON skipped", global: goodGlobal, project: `{bad`, projectSkipped: true},
		{name: "project old systemPrompt skipped", global: goodGlobal, project: `{"systemPrompt": "old"}`, projectSkipped: true},
		{name: "project missing model skipped", global: goodGlobal, project: `{"defaultModel": "nope"}`, projectSkipped: true},
		{name: "broken project headless exits", global: goodGlobal, project: `{bad`, headless: true, fails: true},
		{name: "broken project and global repairs", global: brokenGlobal, project: `{bad`, repair: true, projectSkipped: true},
		{name: "model typo still exits", global: goodGlobal, project: `{"shellTimeoutMs": 7}`, model: "typo", fails: true},
		{name: "keeps good project", global: goodGlobal, project: `{"shellTimeoutMs": 7}`, shellTimeout: 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			g := writeCfg(t, dir, "g.json", c.global)
			p := ""
			if c.project != "" {
				p = writeCfg(t, dir, "p.json", c.project)
			}
			d, err := startupPlan(g, p, c.model, c.headless)
			if c.fails {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want error containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("d = %+v err = %v", d, err)
			}
			if d.Repair != c.repair {
				t.Errorf("Repair = %v, want %v", d.Repair, c.repair)
			}
			if c.repair {
				if d.LoadErr == nil {
					t.Error("LoadErr = nil, want the global load error")
				}
				if len(d.Settings.ModelConfig) != 0 {
					t.Errorf("repair settings should be defaults plus project: %+v", d.Settings)
				}
			} else if d.Settings.DefaultModel != "a" {
				t.Errorf("settings should come from the global file: %+v", d.Settings)
			}
			if c.shellTimeout != 0 && d.Settings.ShellTimeoutMs != c.shellTimeout {
				t.Errorf("ShellTimeoutMs = %d, want %d", d.Settings.ShellTimeoutMs, c.shellTimeout)
			}
			if c.projectSkipped {
				if d.ProjectErr == nil || d.ProjectPath != "" {
					t.Errorf("want project skipped: ProjectErr = %v, ProjectPath = %q", d.ProjectErr, d.ProjectPath)
				}
				if data, _ := os.ReadFile(p); string(data) != c.project {
					t.Errorf("project file changed: %s", data)
				}
			} else if d.ProjectErr != nil || d.ProjectPath != p {
				t.Errorf("want project kept: ProjectErr = %v, ProjectPath = %q, want path %q", d.ProjectErr, d.ProjectPath, p)
			}
		})
	}
}

func TestSystemPrompt_Skills(t *testing.T) {
	cwd, home := t.TempDir(), t.TempDir()
	dir := filepath.Join(cwd, ".agents", "skills", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCfg(t, dir, "SKILL.md", "---\ndescription: Does x.\n---\nBody\n")

	var s config.Settings
	prompt, view := systemPrompt(s, cwd, scanSkills(s, cwd, home))
	if !strings.Contains(prompt.Text(), "<name>x</name>") || !strings.Contains(view, "[skills: 1 found]") {
		t.Errorf("enabled: prompt %q view %q", prompt.Text(), view)
	}

	off := false
	s.Skills = &config.SkillsConfig{Enabled: &off}
	set := scanSkills(s, cwd, home)
	if set != nil {
		t.Errorf("scanSkills with skills off = %+v, want nil", set)
	}
	prompt, view = systemPrompt(s, cwd, set)
	if strings.Contains(prompt.Text(), "<name>x</name>") || !strings.Contains(view, "[skills: off]") {
		t.Errorf("off: prompt %q view %q", prompt.Text(), view)
	}

	s.Skills = &config.SkillsConfig{Disabled: []string{"x"}}
	if _, view = systemPrompt(s, cwd, scanSkills(s, cwd, home)); !strings.Contains(view, "[skills: none found]") {
		t.Errorf("all disabled: view %q", view)
	}
}
