//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/session/sessiontest"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type e2eConfig struct {
	baseURL string
	wire    config.Wire
	model   string
	apiKey  string
}

type e2eConfigFile struct {
	Endpoint string `json:"endpoint"`
	Wire     string `json:"wire"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
}

func loadE2EConfig(t *testing.T) e2eConfig {
	t.Helper()

	var file e2eConfigFile
	data, err := os.ReadFile(filepath.Join(".", "e2e.config.json"))
	if err == nil {
		if jerr := json.Unmarshal(data, &file); jerr != nil {
			t.Fatalf("e2e.config.json: %v", jerr)
		}
	}

	baseURL := envOr("GOHOME_E2E_ENDPOINT", file.Endpoint)
	if baseURL == "" {
		t.Skip("no e2e endpoint configured (set GOHOME_E2E_ENDPOINT or create e2e.config.json)")
	}
	wire := config.Wire(envOr("GOHOME_E2E_WIRE", file.Wire))
	if wire == "" {
		wire = config.WireAnthropic
	}
	model := envOr("GOHOME_E2E_MODEL", file.Model)
	if model == "" {
		t.Fatal("GOHOME_E2E_MODEL must be set (env or e2e.config.json)")
	}
	apiKey := envOr("GOHOME_E2E_API_KEY", file.APIKey)
	if apiKey == "" {
		t.Fatal("GOHOME_E2E_API_KEY must be set (env or e2e.config.json)")
	}
	return e2eConfig{baseURL: baseURL, wire: wire, model: model, apiKey: apiKey}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type recordingFrontend struct {
	mu     sync.Mutex
	events []agent.Event
}

func (r *recordingFrontend) Emit(_ string, ev agent.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

func (r *recordingFrontend) RequestApproval(_ context.Context, _ guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	return guard.ApprovalDecision{Outcome: guard.AllowOnce}, nil
}

func (r *recordingFrontend) AwaitUserInput(_ context.Context) (agent.UserInput, error) {
	return agent.UserInput{}, errors.New("no interactive input in e2e tests")
}

func (r *recordingFrontend) SteerCh() <-chan string {
	return nil
}

func text(role common.Role, s string) common.Message {
	return common.Message{Role: role, Content: []common.Block{{Kind: common.BlockText, Text: s}}}
}

func lastAssistantReply(history []common.Message) string {
	var last string
	for _, msg := range history {
		if msg.Role == common.RoleAssistant {
			for _, b := range msg.Content {
				if b.Kind == common.BlockText {
					last = b.Text
				}
			}
		}
	}
	return last
}

func runJSONL(ctx context.Context, t *testing.T, a *agent.Agent, hfe *headless.Frontend, sess *session.Session) int {
	t.Helper()
	turns := 0
	for {
		in, inputErr := hfe.AwaitUserInput(ctx)
		if inputErr != nil {
			if errors.Is(inputErr, headless.ErrExit) {
				return turns
			}
			t.Fatalf("AwaitUserInput: %v", inputErr)
		}
		sess.History = append(sess.History, text(common.RoleUser, in.Text))
		if runErr := a.Run(ctx, sess); runErr != nil {
			t.Fatalf("agent.Run (turn %d): %v", turns, runErr)
		}
		turns++
	}
}

func newE2EAgent(t *testing.T, cfg e2eConfig, fe agent.Frontend, maxTokens int, history []common.Message, extraTools ...tools.Tool) (*agent.Agent, *session.Session) {
	t.Helper()
	sess := session.NewSession("e2e-test", t.TempDir(), cfg.model, string(cfg.wire))
	sess.History = history
	path := filepath.Join(sess.CWD(), "e2e.jsonl")
	return agentFor(t, cfg, fe, sess, path, maxTokens, append([]tools.Tool{tools.ReadTool{}}, extraTools...)...), sess
}

func agentFor(t *testing.T, cfg e2eConfig, fe agent.Frontend, sess *session.Session, path string, maxTokens int, toolList ...tools.Tool) *agent.Agent {
	t.Helper()
	client, err := llm.New(config.ModelConfig{Wire: cfg.wire, BaseURL: cfg.baseURL, ModelName: cfg.model}, cfg.apiKey, nil)
	if err != nil {
		t.Fatalf("llm.New: %v", err)
	}
	reg := tools.NewRegistry()
	for _, tool := range toolList {
		reg.Register(tool)
	}
	g := guard.NewGuard(guard.Compile(guard.WhitelistFile{}, guard.WhitelistFile{}, ""), fe, nil)
	g.SetYolo(true)
	state := agent.NewSessionState(sess, sessiontest.OpenWriter(t, path), client)
	state.SetModelSettings(agent.ModelSettings{Name: sess.Model, ConfigName: sess.ModelConfig, MaxTokens: maxTokens})
	return &agent.Agent{
		Tools:    reg,
		Guard:    g,
		Frontend: fe,
		State:    state,
		Prompt:   sysprompt.Prompt{Identity: "You are a helpful assistant."},
	}
}

func run(t *testing.T, a *agent.Agent, sess *session.Session, limit time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	if err := a.Run(ctx, sess); err != nil {
		t.Fatalf("agent.Run: %v", err)
	}
}

func (r *recordingFrontend) count(match func(agent.Event) bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, ev := range r.events {
		if match(ev) {
			n++
		}
	}
	return n
}

func TestE2ESmokeRoundtrip(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}
	history := []common.Message{text(common.RoleUser, "Reply with the single word: pong.")}

	a, sess := newE2EAgent(t, cfg, fe, 256, history)

	run(t, a, sess, 60*time.Second)

	lastAssistantText := lastAssistantReply(sess.History)
	if lastAssistantText == "" {
		t.Error("last assistant message text is empty")
	}
	t.Logf("assistant replied: %q", lastAssistantText)
}

func TestE2EHeadlessToolCall(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}

	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(testFile, []byte("hello-gohome"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	prompt := fmt.Sprintf("Read the file at %s and tell me its exact content. Reply with just the content, nothing else.", testFile)
	history := []common.Message{text(common.RoleUser, prompt)}

	a, sess := newE2EAgent(t, cfg, fe, 256, history)

	run(t, a, sess, 120*time.Second)

	if fe.count(func(ev agent.Event) bool { return ev.Kind == agent.EventToolResult }) == 0 {
		t.Error("expected at least one EventToolResult (tool call)")
	}

	lastAssistantText := lastAssistantReply(sess.History)
	if !strings.Contains(lastAssistantText, "hello-gohome") {
		t.Errorf("assistant reply should contain 'hello-gohome', got: %q", lastAssistantText)
	}
	t.Logf("assistant replied: %q", lastAssistantText)
}

func TestE2EHeadlessMultiTurn(t *testing.T) {
	cfg := loadE2EConfig(t)

	input := strings.Join([]string{
		`{"type":"user_message","content":"What is 2+2? Reply with just the number."}`,
		`{"type":"exit"}`,
	}, "\n") + "\n"

	var output strings.Builder
	hfe := headless.NewInteractiveFrontend(
		strings.NewReader(input),
		&output,
		headless.Options{Policy: headless.PolicyYolo, Stderr: os.Stderr},
	)

	sess := session.NewSession("e2e-multi", t.TempDir(), cfg.model, string(cfg.wire))
	a := agentFor(t, cfg, hfe, sess, filepath.Join(sess.CWD(), "e2e.jsonl"), 64)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	runJSONL(ctx, t, a, hfe, sess)

	lastAssistantText := lastAssistantReply(sess.History)
	if !strings.Contains(lastAssistantText, "4") {
		t.Errorf("assistant should have responded with '4', got: %q", lastAssistantText)
	}

	if output.Len() == 0 {
		t.Error("expected verbose JSONL output, got nothing")
	}
	t.Logf("assistant replied: %q", lastAssistantText)
	t.Logf("output length: %d bytes", output.Len())
}

func compactSummary(t *testing.T, history []common.Message) string {
	t.Helper()
	summary := ""
	for _, msg := range history {
		for _, b := range msg.Content {
			if b.Kind == common.BlockText && strings.HasPrefix(b.Text, session.CompactSummaryPrefix) {
				summary = strings.TrimPrefix(b.Text, session.CompactSummaryPrefix)
			}
		}
	}
	t.Logf("summary: %q", summary)
	return summary
}

func TestE2EAutoCompact(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}

	var history []common.Message
	for i := 0; i < 10; i++ {
		history = append(history,
			text(common.RoleUser, fmt.Sprintf("Tell me about topic %d in detail.", i)),
			text(common.RoleAssistant, strings.Repeat(fmt.Sprintf("Here is a detailed explanation about topic %d. ", i), 50)),
		)
	}
	history = append(history, text(common.RoleUser, "Summarize everything we discussed. Reply briefly."))

	a, sess := newE2EAgent(t, cfg, fe, 4096, history)
	ms := a.State.ModelSettings()
	ms.ContextWindow = 128000
	a.State.SetModelSettings(ms)

	a.CompactCfg = agent.CompactConfig{
		Enabled:    true,
		Mode:       "percentage",
		TriggerPct: 0.01,
	}

	run(t, a, sess, 120*time.Second)

	fe.mu.Lock()
	var sawCompacted bool
	for _, ev := range fe.events {
		if ev.Kind == agent.EventCompacted {
			sawCompacted = true
			t.Logf("compaction: %d -> %d tokens", ev.CompactBefore, ev.CompactAfter)
		}
	}
	fe.mu.Unlock()
	if !sawCompacted {
		t.Error("expected EventCompacted but it was not emitted")
	}

	summary := compactSummary(t, sess.History)
	switch {
	case strings.TrimSpace(summary) == "":
		t.Error("no compaction summary in history")
	case strings.Contains(summary, "[Tool call:") || strings.Contains(summary, "<tool_call>"):
		t.Errorf("summary is a tool call written as text: %q", summary)
	case !strings.Contains(strings.ToLower(summary), "topic"):
		t.Errorf("summary does not mention the conversation's topics: %q", summary)
	}

	lastAssistantText := lastAssistantReply(sess.History)
	if lastAssistantText == "" {
		t.Error("no assistant response after compaction")
	}
	t.Logf("post-compaction reply length: %d chars", len(lastAssistantText))
}

func TestE2ECompactKeepsTask(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}
	dir := t.TempDir()
	target := filepath.Join(dir, "notes1.txt")

	history := []common.Message{
		text(common.RoleUser, "Hi, we are starting a small notes project."),
		text(common.RoleAssistant, "Great, I am ready to help with the notes project."),
		text(common.RoleUser, fmt.Sprintf("Task list: (1) create the file %s containing exactly the word alpha. Do not do it yet; I will tell you when.", target)),
		text(common.RoleAssistant, "Noted. I will create that file when you tell me to."),
	}
	for i := 0; i < 6; i++ {
		history = append(history,
			text(common.RoleUser, fmt.Sprintf("Tell me about note-taking method %d.", i)),
			text(common.RoleAssistant, strings.Repeat(fmt.Sprintf("Method %d is a way to organise notes by topic. ", i), 40)),
		)
	}
	history = append(history, text(common.RoleUser, "Now carry out item (1) from the task list, using the write tool. Then reply with done."))

	a, sess := newE2EAgent(t, cfg, fe, 4096, history, tools.WriteTool{})
	ms := a.State.ModelSettings()
	ms.ContextWindow = 128000
	a.State.SetModelSettings(ms)
	a.CompactCfg = agent.CompactConfig{Enabled: true, Mode: "percentage", TriggerPct: 0.01}

	run(t, a, sess, 180*time.Second)

	summary := compactSummary(t, sess.History)
	if summary == "" {
		t.Fatal("no compaction summary in history")
	}
	lower := strings.ToLower(summary)
	if strings.Contains(lower, "only summar") || strings.Contains(lower, "asked to summar") || strings.Contains(lower, "requested a summary") {
		t.Errorf("summary reads the summary request as part of the task: %q", summary)
	}
	if !strings.Contains(summary, "notes1.txt") {
		t.Errorf("summary does not keep the pending task (notes1.txt): %q", summary)
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("task not done after compaction: %v", err)
	}
	if !strings.Contains(string(content), "alpha") {
		t.Errorf("notes1.txt = %q, want alpha", content)
	}
}

func TestE2EShellTool(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}

	tmpDir := t.TempDir()
	markerFile := filepath.Join(tmpDir, "marker.txt")
	if err := os.WriteFile(markerFile, []byte("gohome-shell-test"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	prompt := fmt.Sprintf(
		"Run the shell command: cat %s\nTell me exactly what the command output. Reply with just the output, nothing else.",
		markerFile,
	)
	history := []common.Message{text(common.RoleUser, prompt)}

	a, sess := newE2EAgent(t, cfg, fe, 256, history, tools.ShellTool{})

	run(t, a, sess, 120*time.Second)

	if fe.count(func(ev agent.Event) bool {
		return ev.Kind == agent.EventToolResult && ev.Result != nil && !ev.Result.IsError
	}) == 0 {
		t.Error("expected a successful EventToolResult from shell tool")
	}

	lastText := lastAssistantReply(sess.History)
	if !strings.Contains(lastText, "gohome-shell-test") {
		t.Errorf("assistant reply should contain 'gohome-shell-test', got: %q", lastText)
		logHistory(t, sess.History)
	}
	t.Logf("assistant replied: %q", lastText)
}

func logHistory(t *testing.T, history []common.Message) {
	t.Helper()
	for i, msg := range history {
		for _, b := range msg.Content {
			t.Logf("history[%d] %s %s: text=%q input=%s result=%q", i, msg.Role, b.Kind, b.Text, b.InputJSON, b.ResultText)
		}
	}
}

func TestE2EWriteReadChain(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}

	tmpDir := t.TempDir()
	targetFile := filepath.Join(tmpDir, "output.txt")

	prompt := fmt.Sprintf(
		"First, write the text 'gohome-chain-test' to the file %s. "+
			"Then read the file back. "+
			"Tell me exactly what you read. Reply with just the file content, nothing else.",
		targetFile,
	)
	history := []common.Message{text(common.RoleUser, prompt)}

	a, sess := newE2EAgent(t, cfg, fe, 1024, history, tools.WriteTool{})

	run(t, a, sess, 120*time.Second)

	content, err := os.ReadFile(targetFile)
	if err != nil {
		t.Fatalf("file was not created: %v", err)
	}
	if !strings.Contains(string(content), "gohome-chain-test") {
		t.Errorf("file content should contain 'gohome-chain-test', got: %q", string(content))
	}

	lastText := lastAssistantReply(sess.History)
	if !strings.Contains(lastText, "gohome-chain-test") {
		t.Errorf("assistant reply should contain 'gohome-chain-test', got: %q", lastText)
	}
	t.Logf("assistant replied: %q", lastText)
}

func TestE2EEditTool(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}

	tmpDir := t.TempDir()
	targetFile := filepath.Join(tmpDir, "editable.txt")
	if err := os.WriteFile(targetFile, []byte("hello world"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	prompt := fmt.Sprintf(
		"Read the file at %s. Then edit it to replace 'hello' with 'goodbye'. "+
			"After editing, read it again and tell me the new content. Reply with just the final content.",
		targetFile,
	)
	history := []common.Message{text(common.RoleUser, prompt)}

	a, sess := newE2EAgent(t, cfg, fe, 256, history, tools.EditTool{})

	run(t, a, sess, 120*time.Second)

	content, err := os.ReadFile(targetFile)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(content), "goodbye") {
		t.Errorf("file should contain 'goodbye' after edit, got: %q", string(content))
	}
	if strings.Contains(string(content), "hello") {
		t.Errorf("file should no longer contain 'hello' after edit, got: %q", string(content))
	}

	toolResultCount := fe.count(func(ev agent.Event) bool { return ev.Kind == agent.EventToolResult })
	if toolResultCount < 3 {
		t.Errorf("expected at least 3 tool results (read, edit, read), got %d", toolResultCount)
	}

	lastText := lastAssistantReply(sess.History)
	if !strings.Contains(lastText, "goodbye") {
		t.Errorf("assistant reply should contain 'goodbye', got: %q", lastText)
	}
	t.Logf("assistant replied: %q", lastText)
}

func TestE2EToolErrorRecovery(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}

	tmpDir := t.TempDir()
	badPath := filepath.Join(tmpDir, "nonexistent", "missing.txt")
	goodPath := filepath.Join(tmpDir, "fallback.txt")
	if err := os.WriteFile(goodPath, []byte("gohome-recovery-ok"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	prompt := fmt.Sprintf(
		"Try to read the file at %s. It does not exist. "+
			"When the read fails, read %s instead and tell me its content. "+
			"Reply with just the content of the file you successfully read.",
		badPath, goodPath,
	)
	history := []common.Message{text(common.RoleUser, prompt)}

	a, sess := newE2EAgent(t, cfg, fe, 256, history)

	run(t, a, sess, 120*time.Second)

	if fe.count(func(ev agent.Event) bool {
		return ev.Kind == agent.EventToolResult && ev.Result != nil && ev.Result.IsError
	}) == 0 {
		t.Error("expected at least one error tool result (failed read)")
	}
	if fe.count(func(ev agent.Event) bool {
		return ev.Kind == agent.EventToolResult && ev.Result != nil && !ev.Result.IsError
	}) == 0 {
		t.Error("expected at least one successful tool result (recovery read)")
	}

	lastText := lastAssistantReply(sess.History)
	if !strings.Contains(lastText, "gohome-recovery-ok") {
		t.Errorf("assistant reply should contain 'gohome-recovery-ok', got: %q", lastText)
	}
	t.Logf("assistant replied: %q", lastText)
}

func TestE2ESubagentSpawn(t *testing.T) {
	cfg := loadE2EConfig(t)
	fe := &recordingFrontend{}

	a, sess := newE2EAgent(t, cfg, fe, 256, []common.Message{text(common.RoleUser, "Use the subagent tool to delegate this task: 'What is 3 + 7? Reply with just the number.' Then tell me the subagent's answer.")})
	a.Prompt = sysprompt.Prompt{Identity: "You are a helpful assistant. When asked to delegate, use the subagent tool."}
	a.Home = sess.CWD()
	a.Tools.Register(tools.NewSubagentTool(a))

	run(t, a, sess, 180*time.Second)

	child := func(kind agent.EventKind) int {
		return fe.count(func(ev agent.Event) bool { return ev.Kind == kind && strings.Contains(ev.SessionID, "-sub-") })
	}
	if child(agent.EventSessionStarted) == 0 {
		t.Error("expected EventSessionStarted for a child subagent")
	}
	if child(agent.EventSessionEnded) == 0 {
		t.Error("expected EventSessionEnded for a child subagent")
	}

	lastText := lastAssistantReply(sess.History)
	if !strings.Contains(lastText, "10") {
		t.Errorf("assistant reply should contain '10', got: %q", lastText)
	}
	t.Logf("assistant replied: %q", lastText)
}

func TestE2ESessionResume(t *testing.T) {
	cfg := loadE2EConfig(t)

	tmpDir := t.TempDir()
	sessionPath := filepath.Join(tmpDir, "resume-test.jsonl")
	sess1 := session.NewSession("resume-test", tmpDir, cfg.model, string(cfg.wire))
	sess1.History = []common.Message{text(common.RoleUser, "Remember this code word: gohome-persist-7743. Confirm you have memorized it.")}
	a1 := agentFor(t, cfg, &recordingFrontend{}, sess1, sessionPath, 128, tools.ReadTool{})
	w1 := a1.State.Writer()
	w1.Emit(sess1.StartEvent())
	w1.Emit(session.UserMessage{Content: sess1.History[0].Content})
	run(t, a1, sess1, 60*time.Second)
	_ = w1.Close()

	loaded, err := session.Load(sessionPath)
	if err != nil {
		t.Fatalf("session.Load: %v", err)
	}
	loadedHistory := loaded.History

	if loaded.ID != "resume-test" {
		t.Errorf("loaded session ID = %q, want 'resume-test'", loaded.ID)
	}
	if len(loadedHistory) < 2 {
		t.Fatalf("loaded history too short: %d messages (want >= 2: user + assistant)", len(loadedHistory))
	}

	loaded.History = append(loadedHistory, text(common.RoleUser, "What was the code word I asked you to remember? Reply with just the code word."))

	a2 := agentFor(t, cfg, &recordingFrontend{}, loaded, filepath.Join(tmpDir, "resume-test-continued.jsonl"), 128, tools.ReadTool{})
	run(t, a2, loaded, 60*time.Second)

	lastText := lastAssistantReply(loaded.History)
	if !strings.Contains(lastText, "gohome-persist-7743") {
		t.Errorf("resumed agent should recall 'gohome-persist-7743', got: %q", lastText)
	}
	t.Logf("resumed agent replied: %q", lastText)
}

func TestE2EInteractiveWithTools(t *testing.T) {
	cfg := loadE2EConfig(t)

	tmpDir := t.TempDir()
	dataFile := filepath.Join(tmpDir, "data.txt")
	if err := os.WriteFile(dataFile, []byte("gohome-interactive-tools"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	input := strings.Join([]string{
		fmt.Sprintf(`{"type":"user_message","content":"Read the file at %s and tell me its content."}`, dataFile),
		`{"type":"user_message","content":"Now write 'updated-content' to the same file and confirm it was written."}`,
		`{"type":"exit"}`,
	}, "\n") + "\n"

	var output strings.Builder
	hfe := headless.NewInteractiveFrontend(
		strings.NewReader(input),
		&output,
		headless.Options{Policy: headless.PolicyYolo, Stderr: os.Stderr},
	)

	a, sess := newE2EAgent(t, cfg, hfe, 256, nil, tools.WriteTool{})

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	turnCount := runJSONL(ctx, t, a, hfe, sess)

	if turnCount < 2 {
		t.Errorf("expected at least 2 turns, got %d", turnCount)
	}

	content, err := os.ReadFile(dataFile)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(content), "updated-content") {
		t.Errorf("file should contain 'updated-content' after turn 2, got: %q", string(content))
	}

	if output.Len() == 0 {
		t.Error("expected verbose JSONL output, got nothing")
	}
	t.Logf("completed %d turns, output: %d bytes", turnCount, output.Len())
}
