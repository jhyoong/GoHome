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
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// blockingClient sends one delta then blocks until its background context ends.
type blockingClient struct {
	bgCtx context.Context
}

func (c *blockingClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent, 1)
	ch <- common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "partial"}
	go func() {
		<-c.bgCtx.Done()
		close(ch)
	}()
	return ch, nil
}

// recorderFrontend captures events and delivers input from a channel.
type recorderFrontend struct {
	mu     sync.Mutex
	events []agent.Event
	input  chan string
}

func (r *recorderFrontend) Emit(_ string, ev agent.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

func (r *recorderFrontend) RequestApproval(ctx context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	<-ctx.Done()
	return guard.ApprovalDecision{Outcome: guard.Deny}, ctx.Err()
}

func (r *recorderFrontend) AwaitUserInput(ctx context.Context) (string, error) {
	select {
	case s := <-r.input:
		return s, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (r *recorderFrontend) SteerCh() <-chan string {
	return nil
}

func TestRunLoop_CancelMidTurn(t *testing.T) {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	t.Cleanup(bgCancel)

	fe := &recorderFrontend{input: make(chan string, 1)}

	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}
	g := guard.NewGuard(wl, nil, nil)
	g.SetYolo(true)

	sess := session.NewSession("test-cancel", t.TempDir(), "model", "ep")
	writerPath := t.TempDir() + "/test.jsonl"
	writer, err := session.OpenWriter(writerPath)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })

	client := &blockingClient{bgCtx: bgCtx}
	state := agent.NewSessionState(sess, writer, client)

	a := &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    state,
		Prompt:   sysprompt.Prompt{Identity: "test"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		turnMu     sync.Mutex
		turnCancel context.CancelFunc
	)

	// Start runLoop in background.
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLoop(ctx, a, fe, &turnMu, &turnCancel)
	}()

	// Send user input to start a turn.
	fe.input <- "hello"

	// Wait for the blocking client to emit a delta (turn is in flight).
	deadline := time.After(2 * time.Second)
	for {
		fe.mu.Lock()
		n := len(fe.events)
		fe.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for first event")
		case <-time.After(5 * time.Millisecond):
		}
	}

	// Verify turnCancel is set.
	turnMu.Lock()
	if turnCancel == nil {
		t.Fatal("turnCancel should be set while turn is in flight")
	}
	// Cancel the turn (simulating CancelSession callback).
	turnCancel()
	turnCancel = nil
	turnMu.Unlock()

	// Wait for runLoop to process the cancellation and be ready for more input.
	// It should NOT exit — only the per-turn context was cancelled.
	time.Sleep(50 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("runLoop exited — it should continue after a per-turn cancel")
	default:
	}

	// Verify turnCancel was cleared by runLoop.
	turnMu.Lock()
	if turnCancel != nil {
		t.Error("turnCancel should be nil after turn completes")
	}
	turnMu.Unlock()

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

	// Clean shutdown.
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runLoop did not exit after process context cancel")
	}
}

func TestConcurrentSwapAndRun(t *testing.T) {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	t.Cleanup(bgCancel)

	fe := &recorderFrontend{input: make(chan string, 1)}

	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}
	g := guard.NewGuard(wl, nil, nil)
	g.SetYolo(true)

	sess := session.NewSession("test-race", t.TempDir(), "model", "ep")
	writerPath := t.TempDir() + "/test.jsonl"
	writer, err := session.OpenWriter(writerPath)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })

	client := &blockingClient{bgCtx: bgCtx}
	state := agent.NewSessionState(sess, writer, client)
	t.Cleanup(func() { _ = state.Writer().Close() })

	a := &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    state,
		Prompt:   sysprompt.Prompt{Identity: "test"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		turnMu     sync.Mutex
		turnCancel context.CancelFunc
	)

	done := make(chan struct{})
	go func() {
		defer close(done)
		runLoop(ctx, a, fe, &turnMu, &turnCancel)
	}()

	// Start a turn.
	fe.input <- "hello"

	// Wait for turn to be in flight.
	deadline := time.After(2 * time.Second)
	for {
		fe.mu.Lock()
		n := len(fe.events)
		fe.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for first event")
		case <-time.After(5 * time.Millisecond):
		}
	}

	// Queue a swap while the turn is in flight.
	newSess := session.NewSession("swapped", t.TempDir(), "model", "ep")
	newWriterPath := t.TempDir() + "/swapped.jsonl"

	err = state.Swap("new swapped", func(_ *session.Session, _ *session.Writer) (*session.Session, *session.Writer, error) {
		newW, err := session.OpenWriter(newWriterPath)
		if err != nil {
			return nil, nil, err
		}
		return newSess, newW, nil
	})
	if err != nil {
		t.Fatalf("swap error: %v", err)
	}

	// Session should still be the original while turn is in flight.
	if state.Session().ID != "test-race" {
		t.Errorf("session = %q, want test-race (swap is queued)", state.Session().ID)
	}

	// Cancel the turn to let it finish.
	turnMu.Lock()
	if turnCancel != nil {
		turnCancel()
	}
	turnMu.Unlock()

	// Wait for DrainPending to execute.
	time.Sleep(100 * time.Millisecond)

	// After the turn ends, DrainPending should have executed the swap.
	if state.Session().ID != "swapped" {
		t.Errorf("session = %q, want swapped (drain should have run)", state.Session().ID)
	}

	// Check that EventSessionSwapped was emitted.
	fe.mu.Lock()
	var sawSwapped bool
	for _, ev := range fe.events {
		if ev.Kind == agent.EventSessionSwapped && ev.SessionID == "swapped" {
			sawSwapped = true
		}
	}
	fe.mu.Unlock()
	if !sawSwapped {
		t.Error("frontend did not receive EventSessionSwapped")
	}

	// Clean shutdown.
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runLoop did not exit after process context cancel")
	}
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

// writeSession writes a minimal session file with one user message.
func writeSession(t *testing.T, home, cwd string, start session.SessionStart, text string) {
	t.Helper()
	w, err := session.OpenWriter(session.SessionPath(home, cwd, start.ID, start.StartedAt))
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	w.Emit(start)
	w.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: text}}})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// TestPickResume_SkipsChildAndLoadsChildren reproduces audit item D2: the
// child starts after its parent, but --resume must pick the parent, and the
// parent's children must load for display.
func TestPickResume_SkipsChildAndLoadsChildren(t *testing.T) {
	home := t.TempDir()
	cwd := "/home/user/proj"
	now := time.Now().UTC()
	writeSession(t, home, cwd, session.SessionStart{ID: "p1", CWD: cwd, StartedAt: now.Add(-time.Minute)}, "parent")
	writeSession(t, home, cwd, session.SessionStart{ID: "p1-sub-1", ParentID: "p1", CWD: cwd, Depth: 1, StartedAt: now}, "child")

	sess, _, err := pickResume(home, cwd)
	if err != nil {
		t.Fatalf("pickResume: %v", err)
	}
	if sess == nil || sess.ID != "p1" {
		t.Fatalf("pickResume picked %+v, want p1", sess)
	}
	children := loadChildren(home, cwd, sess.ID)
	if len(children) != 1 || children[0].ID != "p1-sub-1" {
		t.Fatalf("loadChildren = %v, want [p1-sub-1]", children)
	}
}

// doneClient answers each request with one text delta and a clean turn end.
type doneClient struct{}

func (doneClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent, 2)
	ch <- common.StreamEvent{Kind: common.EventTextDelta, TextDelta: "ok"}
	ch <- common.StreamEvent{Kind: common.EventTurnDone, StopReason: "end_turn"}
	close(ch)
	return ch, nil
}

func TestRunLoop_WriteFailureIsNoticeOnce(t *testing.T) {
	fe := &recorderFrontend{input: make(chan string, 1)}

	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}
	g := guard.NewGuard(wl, nil, nil)
	g.SetYolo(true)

	sess := session.NewSession("test-write-fail", t.TempDir(), "model", "ep")
	writer, err := session.OpenWriter(t.TempDir() + "/test.jsonl")
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })

	// An unknown event type makes the background writer record an error.
	writer.Emit(42)
	deadline := time.After(2 * time.Second)
	for writer.Err() == nil {
		select {
		case <-deadline:
			t.Fatal("writer error was not recorded")
		case <-time.After(5 * time.Millisecond):
		}
	}

	a := &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    agent.NewSessionState(sess, writer, doneClient{}),
		Prompt:   sysprompt.Prompt{Identity: "test"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var (
		turnMu     sync.Mutex
		turnCancel context.CancelFunc
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLoop(ctx, a, fe, &turnMu, &turnCancel)
	}()

	// Two runs on the same writer: the notice must appear once.
	countRunDone := func() int {
		fe.mu.Lock()
		defer fe.mu.Unlock()
		n := 0
		for _, ev := range fe.events {
			if ev.Kind == agent.EventRunDone {
				n++
			}
		}
		return n
	}
	for run := 1; run <= 2; run++ {
		fe.input <- "hello"
		deadline := time.After(2 * time.Second)
		for countRunDone() < run {
			select {
			case <-deadline:
				t.Fatalf("run %d did not finish", run)
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	cancel()
	<-done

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

// toolCallClient answers each request with one tool call.
type toolCallClient struct{}

func (toolCallClient) Stream(_ context.Context, _ common.Request) (<-chan common.StreamEvent, error) {
	ch := make(chan common.StreamEvent, 2)
	ch <- common.StreamEvent{Kind: common.EventToolCallDone, ToolCallID: "tc1", ToolName: "shell", InputJSON: `{}`}
	ch <- common.StreamEvent{Kind: common.EventTurnDone, StopReason: "tool_use"}
	close(ch)
	return ch, nil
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
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}

	sess := session.NewSession("test-deny", t.TempDir(), "model", "ep")
	writer, err := session.OpenWriter(t.TempDir() + "/test.jsonl")
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	state := agent.NewSessionState(sess, writer, toolCallClient{})
	t.Cleanup(func() { _ = state.Writer().Close() })

	newSess := session.NewSession("swapped", t.TempDir(), "model", "ep")
	newWriterPath := t.TempDir() + "/swapped.jsonl"
	fe := &denyFrontend{recorderFrontend: recorderFrontend{input: make(chan string, 1)}}
	fe.onApproval = func() {
		// The agent is busy here, so the swap is queued.
		_ = state.Swap("new swapped", func(_ *session.Session, oldWriter *session.Writer) (*session.Session, *session.Writer, error) {
			_ = oldWriter.Close()
			newW, err := session.OpenWriter(newWriterPath)
			if err != nil {
				return nil, nil, err
			}
			return newSess, newW, nil
		})
	}

	a := &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    guard.NewGuard(wl, fe, nil),
		Frontend: fe,
		State:    state,
		Prompt:   sysprompt.Prompt{Identity: "test"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var (
		turnMu     sync.Mutex
		turnCancel context.CancelFunc
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLoop(ctx, a, fe, &turnMu, &turnCancel)
	}()

	fe.input <- "hello"

	deadline := time.After(2 * time.Second)
	for state.Session().ID != "swapped" {
		select {
		case <-deadline:
			t.Fatalf("session = %q, want swapped (denied run must drain the pending swap)", state.Session().ID)
		case <-time.After(5 * time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runLoop did not exit after process context cancel")
	}
}

// reqClient records the last request and answers with a clean turn end.
type reqClient struct {
	mu  sync.Mutex
	req common.Request
}

func (c *reqClient) Stream(_ context.Context, req common.Request) (<-chan common.StreamEvent, error) {
	c.mu.Lock()
	c.req = req
	c.mu.Unlock()
	ch := make(chan common.StreamEvent, 1)
	ch <- common.StreamEvent{Kind: common.EventTurnDone, StopReason: "end_turn"}
	close(ch)
	return ch, nil
}

// TestApplyModelConfig_DefaultsAndCurrentModel applies a config with no
// maxTokens, thinking or thinkingBudget to a resumed session saved with an
// old model. maxTokens gets the startup default, thinking is adaptive, and the
// turn sends the new model.
func TestApplyModelConfig_DefaultsAndCurrentModel(t *testing.T) {
	sess := session.NewSession("resumed", t.TempDir(), "old-model", "old-cfg")
	state := agent.NewSessionState(sess, nil, nil)
	client := &reqClient{}

	ctxWin, err := applyModelConfig(state, "fast", config.ModelConfig{ModelName: "new-model", ContextWindow: 32000}, client)
	if err != nil {
		t.Fatalf("applyModelConfig: %v", err)
	}

	if ctxWin != 32000 {
		t.Errorf("context window = %d, want 32000", ctxWin)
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
	if _, _, err := a.Turn(context.Background(), sess); err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if client.req.Model != "new-model" {
		t.Errorf("request model = %q, want new-model", client.req.Model)
	}
	if client.req.MaxTokens != config.DefaultMaxTokens || client.req.Thinking != common.ThinkingModeAdaptive {
		t.Errorf("request limits = %d/%q, want %d/adaptive", client.req.MaxTokens, client.req.Thinking,
			config.DefaultMaxTokens)
	}
}

// TestApplyModelConfig_BudgetMode sends the configured budget and effort.
func TestApplyModelConfig_BudgetMode(t *testing.T) {
	sess := session.NewSession("s", t.TempDir(), "m", "c")
	state := agent.NewSessionState(sess, nil, nil)
	cfg := config.ModelConfig{ModelName: "m", MaxTokens: 8192, ThinkingBudget: 4096, ReasoningEffort: "high", ContextWindow: 32000}

	if _, err := applyModelConfig(state, "c", cfg, &reqClient{}); err != nil {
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
	oldClient := &reqClient{}
	if _, err := applyModelConfig(state, "old", config.ModelConfig{ModelName: "old-model", ContextWindow: 32000}, oldClient); err != nil {
		t.Fatalf("applyModelConfig old: %v", err)
	}

	bad := config.ModelConfig{Wire: config.WireAnthropic, ModelName: "new-model", Thinking: "budget", ThinkingBudget: 8192, MaxTokens: 4096, ContextWindow: 32000}
	_, err := applyModelConfig(state, "bad", bad, &reqClient{})
	if err == nil {
		t.Fatal("expected error for budget >= maxTokens")
	}
	if !strings.Contains(err.Error(), `"bad"`) {
		t.Errorf("error %q should name the model config", err)
	}
	if ms := state.ModelSettings(); ms.ConfigName != "old" || ms.Name != "old-model" {
		t.Errorf("model settings changed to %q/%q, want old/old-model", ms.ConfigName, ms.Name)
	}
	if state.Client() != oldClient {
		t.Error("client changed after a rejected config")
	}
}

// TestCloseWriter_ReportsWriteFailure checks that a write failure still queued
// at shutdown is reported, not lost.
func TestCloseWriter_ReportsWriteFailure(t *testing.T) {
	w, err := session.OpenWriter(filepath.Join(t.TempDir(), "s.jsonl"))
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	// An unknown event type makes the background writer record an error.
	w.Emit(42)
	var stderr strings.Builder
	if err := closeWriter(w, &stderr); err == nil {
		t.Error("closeWriter = nil, want the write error")
	}
	if !strings.Contains(stderr.String(), "session not saved") {
		t.Errorf("stderr = %q, want a session not saved message", stderr.String())
	}
}

func TestCloseWriter_NoErrorIsQuiet(t *testing.T) {
	w, err := session.OpenWriter(filepath.Join(t.TempDir(), "s.jsonl"))
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	w.Emit(session.SessionEnd{Reason: "test"})
	var stderr strings.Builder
	if err := closeWriter(w, &stderr); err != nil {
		t.Errorf("closeWriter = %v, want nil", err)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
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

func TestApplyModelConfig_ContextWindowRequired(t *testing.T) {
	sess := session.NewSession("s", t.TempDir(), "m", "c")
	state := agent.NewSessionState(sess, nil, nil)
	_, err := applyModelConfig(state, "c", config.ModelConfig{ModelName: "m"}, &reqClient{})
	if err == nil || !strings.Contains(err.Error(), "contextWindow is required") {
		t.Errorf("err = %v, want contextWindow required", err)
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

// TestRunLoop_CompactRequest checks that the /compact request runs
// CompactNow: it is not added to the history as a user message, and the
// frontend gets a notice and RunDone.
func TestRunLoop_CompactRequest(t *testing.T) {
	fe := &recorderFrontend{input: make(chan string, 1)}
	wl, err := guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, "")
	if err != nil {
		t.Fatalf("guard compile: %v", err)
	}
	g := guard.NewGuard(wl, nil, nil)
	sess := session.NewSession("test-compact", t.TempDir(), "model", "ep")
	writer, err := session.OpenWriter(t.TempDir() + "/test.jsonl")
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	a := &agent.Agent{
		Tools:    tools.NewRegistry(),
		Guard:    g,
		Frontend: fe,
		State:    agent.NewSessionState(sess, writer, &blockingClient{bgCtx: context.Background()}),
		Prompt:   sysprompt.Prompt{Identity: "test"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var (
		turnMu     sync.Mutex
		turnCancel context.CancelFunc
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLoop(ctx, a, fe, &turnMu, &turnCancel)
	}()

	fe.input <- agent.CompactRequest

	deadline := time.After(2 * time.Second)
	for {
		fe.mu.Lock()
		var gotDone bool
		var notices []string
		for _, ev := range fe.events {
			switch ev.Kind {
			case agent.EventRunDone:
				gotDone = true
			case agent.EventNotice:
				notices = append(notices, ev.Notice)
			}
		}
		fe.mu.Unlock()
		if gotDone {
			if len(notices) != 1 || !strings.HasPrefix(notices[0], "Nothing to compact") {
				t.Errorf("notices = %q, want one 'Nothing to compact' notice", notices)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for RunDone")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done
	if len(sess.History) != 0 {
		t.Errorf("history = %+v, want empty (the request is not a user message)", sess.History)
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

// A failed switch must leave the old writer open, so the current session
// keeps being saved (follow-up 117).
func TestSwitchWriter_OpenFailKeepsOldWriter(t *testing.T) {
	oldPath := filepath.Join(t.TempDir(), "old.jsonl")
	old, err := session.OpenWriter(oldPath)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := switchWriter(old, badWriterPath(t)); err == nil {
		t.Fatal("switchWriter: want error for a bad path")
	}

	old.Emit(session.UserMessage{Content: []common.Block{{Kind: common.BlockText, Text: "still saved"}}})
	if err := old.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "still saved") {
		t.Errorf("old writer dropped the event after a failed switch:\n%s", data)
	}
	if strings.Contains(string(data), "session_end") {
		t.Errorf("old writer got session_end although the switch failed:\n%s", data)
	}
}

func TestSwitchWriter_EndsAndClosesOld(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.jsonl")
	old, err := session.OpenWriter(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	w, err := switchWriter(old, filepath.Join(dir, "new.jsonl"))
	if err != nil {
		t.Fatalf("switchWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	data, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"reason":"switch"`) {
		t.Errorf("old file has no session_end switch:\n%s", data)
	}
}

// A queued swap that fails must tell the user and point the TUI back at the
// session still in use.
func TestDrainPendingSwap_FailureNotice(t *testing.T) {
	sess := session.NewSession("current", t.TempDir(), "model", "ep")
	writer, err := session.OpenWriter(filepath.Join(t.TempDir(), "s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	state := agent.NewSessionState(sess, writer, nil)
	fe := &recorderFrontend{}
	a := &agent.Agent{State: state, Frontend: fe}

	state.MarkBusy()
	bad := badWriterPath(t)
	if err := state.Swap("new other", func(_ *session.Session, old *session.Writer) (*session.Session, *session.Writer, error) {
		w, err := switchWriter(old, bad)
		if err != nil {
			return nil, nil, err
		}
		return session.NewSession("other", t.TempDir(), "model", "ep"), w, nil
	}); err != nil {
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

func TestBuildPromptAppend(t *testing.T) {
	extra := "Run go vet first."
	s := config.Settings{SystemPrompt: &config.SystemPromptConfig{Append: &extra}}
	got := buildPrompt(s, "/work").Text()
	want := sysprompt.Build(nil, agent.EnvBlock("/work")).Text() + "\n\n" + extra
	if got != want {
		t.Errorf("buildPrompt = %q, want %q", got, want)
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

const brokenGlobal = `{"systemPrompt": "old", "modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}, "defaultModel": "a"}`

func TestStartupPlanOK(t *testing.T) {
	dir := t.TempDir()
	g := writeCfg(t, dir, "g.json", `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}, "defaultModel": "a"}`)
	d, err := startupPlan(g, "", "", false)
	if err != nil || d.Repair || d.Settings.DefaultModel != "a" {
		t.Errorf("d = %+v err = %v", d, err)
	}
}

func TestStartupPlanRepairInteractive(t *testing.T) {
	dir := t.TempDir()
	g := writeCfg(t, dir, "g.json", brokenGlobal)
	p := writeCfg(t, dir, "p.json", `{"shellTimeoutMs": 7}`)
	d, err := startupPlan(g, p, "", false)
	if err != nil || !d.Repair || d.LoadErr == nil {
		t.Fatalf("d = %+v err = %v", d, err)
	}
	if d.Settings.ShellTimeoutMs != 7 || len(d.Settings.ModelConfig) != 0 {
		t.Errorf("repair settings should be defaults plus project: %+v", d.Settings)
	}
}

func TestStartupPlanBrokenHeadlessHint(t *testing.T) {
	g := writeCfg(t, t.TempDir(), "g.json", brokenGlobal)
	_, err := startupPlan(g, "", "", true)
	if err == nil || !strings.Contains(err.Error(), "run gohome without --prompt to repair it with the setup wizard") {
		t.Errorf("err = %v", err)
	}
}

const goodGlobal = `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}, "defaultModel": "a"}`

func TestStartupPlanProjectBrokenSkipped(t *testing.T) {
	for name, proj := range map[string]string{
		"bad JSON":         `{bad`,
		"old systemPrompt": `{"systemPrompt": "old"}`,
		"missing model":    `{"defaultModel": "nope"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			g := writeCfg(t, dir, "g.json", goodGlobal)
			p := writeCfg(t, dir, "p.json", proj)
			d, err := startupPlan(g, p, "", false)
			if err != nil || d.Repair || d.ProjectErr == nil || d.ProjectPath != "" {
				t.Fatalf("d = %+v err = %v, want project skipped", d, err)
			}
			if d.Settings.DefaultModel != "a" {
				t.Errorf("settings should be global only: %+v", d.Settings)
			}
			if data, _ := os.ReadFile(p); string(data) != proj {
				t.Errorf("project file changed: %s", data)
			}
		})
	}
}

func TestStartupPlanProjectBrokenHeadlessExits(t *testing.T) {
	dir := t.TempDir()
	g := writeCfg(t, dir, "g.json", goodGlobal)
	p := writeCfg(t, dir, "p.json", `{bad`)
	if _, err := startupPlan(g, p, "", true); err == nil {
		t.Error("want an error in headless mode")
	}
}

func TestStartupPlanProjectAndGlobalBrokenRepairs(t *testing.T) {
	dir := t.TempDir()
	g := writeCfg(t, dir, "g.json", brokenGlobal)
	p := writeCfg(t, dir, "p.json", `{bad`)
	d, err := startupPlan(g, p, "", false)
	if err != nil || !d.Repair || d.ProjectErr == nil || d.ProjectPath != "" {
		t.Errorf("d = %+v err = %v, want global repair with project skipped", d, err)
	}
}

func TestStartupPlanModelTypoStillExits(t *testing.T) {
	dir := t.TempDir()
	g := writeCfg(t, dir, "g.json", goodGlobal)
	p := writeCfg(t, dir, "p.json", `{"shellTimeoutMs": 7}`)
	if _, err := startupPlan(g, p, "typo", false); err == nil {
		t.Error("want an error for an unknown --model")
	}
}

func TestStartupPlanKeepsGoodProject(t *testing.T) {
	dir := t.TempDir()
	g := writeCfg(t, dir, "g.json", goodGlobal)
	p := writeCfg(t, dir, "p.json", `{"shellTimeoutMs": 7}`)
	d, err := startupPlan(g, p, "", false)
	if err != nil || d.ProjectErr != nil || d.ProjectPath != p || d.Settings.ShellTimeoutMs != 7 {
		t.Errorf("d = %+v err = %v", d, err)
	}
}
