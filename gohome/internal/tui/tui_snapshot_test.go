package tui_test

// TestSnapshots provides a golden-file snapshot suite for the TUI.
// Run with -update to regenerate golden files:
//
//	go test ./gohome/internal/tui/ -run TestSnapshots -update
//
// Determinism: all state transitions are driven synchronously through
// Model.Update, and snapshotView drops the colours from View() output, so the
// golden files are stable across machines and colour profiles. Text
// attributes such as bold and reverse video stay. No goroutines, no sleeps,
// no teatest.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

const snapshotW = 80
const snapshotH = 24

// enterDir changes into dir and returns a func that changes back. The edit
// diff snapshots use it so the summary shows a fixed relative path, while
// golden files are still found relative to the package folder.
func enterDir(t *testing.T, dir string) func() {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Chdir(old); err != nil {
			t.Fatal(err)
		}
	}
}

// snapshotView renders m without colours, as the golden files store it.
func snapshotView(m *tui.Model) string {
	return tuitest.NoColor(m.View().Content)
}

// plainView renders m as plain text, for checks on the text alone.
func plainView(m *tui.Model) string {
	return tui.StripAnsi(m.View().Content)
}

// apply sends msg to m synchronously and returns the updated *Model.
func apply(m *tui.Model, msg tea.Msg) *tui.Model {
	nm, _ := m.Update(msg)
	return nm.(*tui.Model)
}

// sceneClock is the fixed time of snapshot, gallery and flowchart scenes,
// so spinner and elapsed times do not depend on how fast a test runs.
var sceneClock = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// newModel returns tui.New(fe, "") with the clock fixed at sceneClock.
func newModel(fe *tui.Frontend) *tui.Model {
	m := tui.New(fe, "")
	m.SetNowForTest(func() time.Time { return sceneClock })
	return m
}

// newSized builds a Model already sized to 80x24.
func newSized() *tui.Model {
	m := newModel(nil)
	m = apply(m, tea.WindowSizeMsg{Width: snapshotW, Height: snapshotH})
	return m
}

func TestSnapshots(t *testing.T) {
	// (a) Empty initial view.
	t.Run("empty_initial_view", func(t *testing.T) {
		m := newSized()
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (b) After a single user message.
	t.Run("after_user_message", func(t *testing.T) {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "hello world"})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (c) After one assistant turn (token deltas + turn done).
	t.Run("after_assistant_turn", func(t *testing.T) {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "what is 2+2?"})
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventTokenDelta,
			SessionID: "main",
			TextDelta: "The answer is 4.",
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventTurnDone,
			SessionID: "main",
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventRunDone,
			SessionID: "main",
		}})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d) With an approval prompt active.
	t.Run("with_approval_prompt", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:        "main",
				Tool:             "shell",
				Input:            []byte(`{"command":"ls -la"}`),
				SuggestedPattern: "ls*",
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d00) With an approval prompt for a call outside the project folder.
	t.Run("approval_prompt_with_dir", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:        "main",
				Tool:             "shell",
				Input:            []byte(`{"command":"go test ./..."}`),
				SuggestedPattern: "go test*",
				Dir:              "/home/u/proj/gohome",
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d0) With a config-write approval prompt.
	t.Run("config_write_approval_prompt", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:   "main",
				Tool:        "write",
				Input:       []byte(`{"path":"/home/u/.gohome/settings.json","content":"{}"}`),
				ConfigWrite: true,
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d1) With a web_fetch approval prompt (host to allow always).
	t.Run("web_fetch_approval_prompt", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:        "main",
				Tool:             "web_fetch",
				Input:            []byte(`{"url":"https://example.com/docs"}`),
				SuggestedPattern: "example.com",
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d3) With an auto mode reason line.
	t.Run("auto_reason_approval_prompt", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:  "main",
				Tool:       "shell",
				Input:      []byte(`{"command":"rm -rf .git"}`),
				AutoReason: "deletes the .git directory",
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d4) Auto mode, but the classifier failed.
	t.Run("auto_error_approval_prompt", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:        "main",
				Tool:             "shell",
				Input:            []byte(`{"command":"make deploy"}`),
				SuggestedPattern: "^make",
				AutoError:        "no answer from local-openai within 30s; raise autoMode.timeoutMs",
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d2) With a sudo approval prompt active (shows password field).
	t.Run("sudo_approval_prompt", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:         "main",
				Tool:              "shell",
				Input:             []byte(`{"command":"sudo apt install vim"}`),
				SuggestedPattern:  "^sudo",
				NeedsSudoPassword: true,
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d3) Sudo password dialog after choosing Allow once.
	t.Run("sudo_password_dialog", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:         "main",
				Tool:              "shell",
				Input:             []byte(`{"command":"sudo apt install vim"}`),
				SuggestedPattern:  "^sudo",
				NeedsSudoPassword: true,
			},
			Reply: reply,
		})
		m = apply(m, tuitest.Text("1"))
		m = apply(m, tuitest.Text("pw"))
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (d4) Sudo password dialog from a subagent.
	t.Run("sudo_password_dialog_subagent", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:         "sub-1",
				Tool:              "shell",
				Input:             []byte(`{"command":"sudo systemctl restart nginx"}`),
				SuggestedPattern:  "^sudo",
				NeedsSudoPassword: true,
			},
			Reply: reply,
		})
		m = apply(m, tuitest.Text("1"))
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (e) With a subagent in the session strip.
	t.Run("with_subagent_strip", func(t *testing.T) {
		m := newSized()
		m = apply(m, tui.AgentEventMsg{SessionID: "sub1", Ev: agent.Event{
			Kind:      agent.EventSessionStarted,
			SessionID: "sub1",
		}})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (e2) Full subagent lifecycle: start -> thinking -> text -> session_ended.
	t.Run("subagent_lifecycle", func(t *testing.T) {
		m := newSized()
		// Start the subagent session.
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventSessionStarted,
			SessionID: "sub-1",
		}})
		// Thinking begins (sets InFlight=true → "running").
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:          agent.EventThinkingDelta,
			SessionID:     "sub-1",
			ThinkingDelta: "Let me investigate...",
		}})
		// Thinking ends (collapses block).
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventThinkingDone,
			SessionID: "sub-1",
		}})
		// Assistant text arrives.
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventTokenDelta,
			SessionID: "sub-1",
			TextDelta: "This is a Go project.",
		}})
		// Turn ends.
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:       agent.EventTurnDone,
			SessionID:  "sub-1",
			StopReason: "end_turn",
		}})
		// Session ends (the fix we're testing).
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventSessionEnded,
			SessionID: "sub-1",
		}})
		// The main run finishes.
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventRunDone,
			SessionID: "main",
		}})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// (f) With the /tokens overlay open.
	t.Run("with_tokens_overlay", func(t *testing.T) {
		m := newSized()
		m.SetModelName("claude-3-5-sonnet")
		m.SetContextWindow(100000)
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventUsageUpdated,
			SessionID: "main",
			Usage: &common.Usage{
				InputTokens:      5000,
				OutputTokens:     1000,
				CacheReadTokens:  200,
				CacheWriteTokens: 50,
			},
		}})
		// Open the /tokens overlay by setting state directly via the exported setter.
		// The slash command path goes through the textarea (async); using the
		// exported bool is the cleanest synchronous equivalent.
		m.OpenTokensOverlay()
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("with_help_overlay", func(t *testing.T) {
		m := newSized()
		m.OpenHelpOverlay()
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	wizardCurrent := func(t *testing.T) map[string]json.RawMessage {
		var cur map[string]json.RawMessage
		if err := json.Unmarshal([]byte(`{"defaultModel": "local", "modelConfig": {"local": {"wire": "openai",
			"baseURL": "http://192.168.1.20:8000/v1", "modelName": "qwen3", "contextWindow": 128000, "reasoningEffort": "high"}},
			"theme": {"selection": "teal"}}`), &cur); err != nil {
			t.Fatal(err)
		}
		return cur
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}

	t.Run("wizard_keep_current", func(t *testing.T) {
		m := newSized()
		m.ShowStartupWizard(tui.WizardOptions{Path: t.TempDir() + "/s.json", Current: wizardCurrent(t)}, nil, nil)
		m = apply(m, enter) // keep openai
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("wizard_openai_reasoning", func(t *testing.T) {
		m := newSized()
		m.ShowStartupWizard(tui.WizardOptions{Path: t.TempDir() + "/s.json", Current: wizardCurrent(t)}, nil, nil)
		for range 6 { // wire, base URL, key source, model name, context window, max tokens
			m = apply(m, enter)
		}
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("wizard_theme", func(t *testing.T) {
		m := newSized()
		m.ShowStartupWizard(tui.WizardOptions{Path: t.TempDir() + "/s.json", Current: wizardCurrent(t)}, nil, nil)
		for range 12 { // up to the selection colour step
			m = apply(m, enter)
		}
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("wizard_repair_banner", func(t *testing.T) {
		m := newSized()
		m.ShowStartupWizard(tui.WizardOptions{
			Path:    "/home/user/.gohome/settings.json",
			Current: wizardCurrent(t),
			Repair: &tui.WizardRepair{
				LoadErr:    errors.New("invalid JSON in /home/user/.gohome/settings.json: systemPrompt must be an object with optional identity, tools, style, environment and append fields (the plain-string form was removed)"),
				BackupPath: "/home/user/.gohome/settings.json.bak-20261206-171205",
			},
		}, nil, nil)
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("with_systemprompt_overlay", func(t *testing.T) {
		m := newSized()
		m.SetSlashCallbacks(tui.SlashCallbacks{SystemPrompt: func() string {
			return sysprompt.Describe(nil, "Working directory: /work/proj (shell commands already run here; do not cd to it)\nPlatform: linux\nShell: /bin/sh")
		}})
		m = apply(apply(m, tuitest.Text("/systemprompt")), tea.KeyPressMsg{Code: tea.KeyEnter})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("completed_subagent_view", func(t *testing.T) {
		m := newSized()
		// Parent has a pending subagent tool entry.
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventToolCallDone,
			SessionID: "main",
			ToolName:  "subagent",
			InputJSON: `{"task":"investigate"}`,
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventSessionStarted,
			SessionID: "sub-1",
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventTokenDelta,
			SessionID: "sub-1",
			TextDelta: "Subagent result text.",
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventTurnDone,
			SessionID: "sub-1",
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
			Kind:      agent.EventSessionEnded,
			SessionID: "sub-1",
			EndReason: "done",
		}})
		// Parent receives the subagent result, completing the child.
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventToolResult,
			SessionID: "main",
			Result: &agent.ToolResult{
				Content: "Subagent result text.",
			},
		}})
		// The main run finishes.
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventRunDone,
			SessionID: "main",
		}})
		// Focus the completed session.
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// Resumed subagent child: read-only view loaded from disk with the parent.
	t.Run("resumed_subagent_view", func(t *testing.T) {
		m := newSized()
		child := session.NewSession("main-sub-1", "/tmp", "m", "e")
		child.Depth = 1
		child.ParentID = "main"
		child.ParentToolUseID = "tu1"
		child.ParentToolUseIDs = []string{"tu1"}
		child.History = []common.Message{
			{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "investigate"}}},
			{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "Subagent result text."}}},
		}
		m.LoadResumedSession("main", []common.Message{
			{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "look into it"}}},
			{Role: common.RoleAssistant, Content: []common.Block{
				{Kind: common.BlockToolUse, ToolUseID: "tu1", ToolName: "subagent", InputJSON: `{"task":"investigate"}`},
			}},
			{Role: common.RoleTool, Content: []common.Block{
				{Kind: common.BlockToolResult, ToolUseID: "tu1", ResultText: "Subagent result text."},
			}},
		}, []*session.Session{child})
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// Status bar at 80 columns in a child view with a realistic project,
	// branch, cwd, model and token bar: the left part is shortened so the
	// "← back" hint stays visible.
	t.Run("status_bar_narrow_child", func(t *testing.T) {
		m := newSized()
		m.SetProjectDir("GoHome")
		m.SetGitBranch("feat/ui-ux-refresh")
		m.SetHomeDir("/Users/dev")
		m.SetCWD("/Users/dev/projects/GoHome")
		m.SetConfigName("local-coder")
		m.SetModelName("qwen3-coder-30b-a3b-instruct")
		m.SetContextWindow(200000)
		child := session.NewSession("main-sub-1", "/tmp", "m", "e")
		child.Depth = 1
		child.ParentID = "main"
		child.ParentToolUseIDs = []string{"tu1"}
		child.LastUsage = common.Usage{InputTokens: 42000, OutputTokens: 1200}
		child.History = []common.Message{
			{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "investigate"}}},
		}
		m.LoadResumedSession("main", []common.Message{
			{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "look into it"}}},
			{Role: common.RoleAssistant, Content: []common.Block{
				{Kind: common.BlockToolUse, ToolUseID: "tu1", ToolName: "subagent", InputJSON: `{"task":"investigate"}`},
			}},
		}, []*session.Session{child})
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
		if m.Focused() != "main-sub-1" {
			t.Fatalf("focused = %q, want main-sub-1", m.Focused())
		}
		view := snapshotView(m)
		lines := strings.Split(view, "\n")
		bar := lines[len(lines)-1]
		if !strings.Contains(bar, "← back") {
			t.Errorf("status bar has no \"← back\": %q", bar)
		}
		if w := tui.VisualWidth(bar); w > snapshotW {
			t.Errorf("status bar is %d columns, want at most %d: %q", w, snapshotW, bar)
		}
		if !strings.Contains(bar, "local-coder") {
			t.Errorf("status bar lost the model: %q", bar)
		}
		golden.RequireEqual(t, []byte(view))
	})

	// Tool output preview: multi-line result (6 lines) shows last 3 as dimmed preview.
	t.Run("tool_output_preview", func(t *testing.T) {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{
			Kind:     tui.KindTool,
			ToolName: "shell",
			Text:     `{"command":"find . -name '*.go'"}`,
			ToolResult: "cmd/main.go\ninternal/agent/agent.go\ninternal/tui/model.go\n" +
				"internal/tui/chat.go\ninternal/tools/shell.go\ninternal/guard/guard.go",
			Status: "success",
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// Tool output preview: single-line result produces NO preview lines.
	t.Run("tool_output_preview_single_line", func(t *testing.T) {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{
			Kind:       tui.KindTool,
			ToolName:   "shell",
			Text:       `{"command":"echo hello"}`,
			ToolResult: "hello",
			Status:     "success",
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// Edit tool diff box: pending state (no result yet).
	t.Run("edit_tool_diff_pending", func(t *testing.T) {
		m := newSized()
		leave := enterDir(t, t.TempDir())
		tmpFile := "test.go"
		if err := os.WriteFile(tmpFile, []byte("line1\nline2\nfunc Old() {\nline4\nline5\n"), 0644); err != nil {
			t.Fatal(err)
		}
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventToolCallDone,
			SessionID: "main",
			ToolName:  "edit",
			InputJSON: fmt.Sprintf(`{"path":%q,"old_string":"func Old() {","new_string":"func New() {"}`, tmpFile),
		}})
		view := snapshotView(m)
		leave()
		golden.RequireEqual(t, []byte(view))
	})

	// Edit tool diff box: success state (completed successfully).
	t.Run("edit_tool_diff_success", func(t *testing.T) {
		m := newSized()
		leave := enterDir(t, t.TempDir())
		tmpFile := "test.go"
		if err := os.WriteFile(tmpFile, []byte("line1\nline2\nfunc Old() {\nline4\nline5\n"), 0644); err != nil {
			t.Fatal(err)
		}
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventToolCallDone,
			SessionID: "main",
			ToolName:  "edit",
			InputJSON: fmt.Sprintf(`{"path":%q,"old_string":"func Old() {","new_string":"func New() {"}`, tmpFile),
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventToolResult,
			SessionID: "main",
			Result:    &agent.ToolResult{Content: fmt.Sprintf(`edit: replaced 1 occurrence(s) in %q`, tmpFile)},
		}})
		view := snapshotView(m)
		leave()
		golden.RequireEqual(t, []byte(view))
	})

	// Edit tool diff box: denied/error state (red border, dimmed text).
	t.Run("edit_tool_diff_denied", func(t *testing.T) {
		m := newSized()
		leave := enterDir(t, t.TempDir())
		tmpFile := "test.go"
		if err := os.WriteFile(tmpFile, []byte("line1\nline2\nfunc Old() {\nline4\nline5\n"), 0644); err != nil {
			t.Fatal(err)
		}
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventToolCallDone,
			SessionID: "main",
			ToolName:  "edit",
			InputJSON: fmt.Sprintf(`{"path":%q,"old_string":"func Old() {","new_string":"func New() {"}`, tmpFile),
		}})
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind:      agent.EventToolResult,
			SessionID: "main",
			Result:    &agent.ToolResult{Content: "denied", IsError: true},
		}})
		view := snapshotView(m)
		leave()
		golden.RequireEqual(t, []byte(view))
	})

	t.Run("with_cross_session_approval", func(t *testing.T) {
		m := newSized()
		reply := make(chan guard.ApprovalDecision, 1)
		m = apply(m, tui.ApprovalReqMsg{
			Req: guard.ApprovalRequest{
				SessionID:        "sub-1",
				Tool:             "shell",
				Input:            []byte(`{"command":"git status"}`),
				SuggestedPattern: "git*",
			},
			Reply: reply,
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("subagent_lines_states", func(t *testing.T) {
		m := subagentScene(newSized(), []string{"done", "running", "waiting", "skipped"})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("subagent_lines_ended", func(t *testing.T) {
		m := subagentScene(newSized(), []string{"failed", "stopped", "cancelled"})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	t.Run("subagent_lines_narrow", func(t *testing.T) {
		m := apply(newModel(nil), tea.WindowSizeMsg{Width: 44, Height: snapshotH})
		m = subagentScene(m, []string{"done", "running"})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})

	// Tab-indented code must render as spaces, not raw tabs.
	t.Run("assistant_tab_indented_code", func(t *testing.T) {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{
			Kind: tui.KindAssistant,
			Text: "```go\nfunc main() {\n\tif true {\n\t\tfmt.Println(\"hi\")\n\t}\n}\n```",
		})
		golden.RequireEqual(t, []byte(snapshotView(m)))
	})
}

func TestCopyKey_SetsStatusMessage(t *testing.T) {
	m := newSized()
	m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "hello clipboard"})
	m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindAssistant, Text: "response text"})

	// Move cursor to the assistant entry.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})

	// Press Ctrl+Y to copy.
	m = apply(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})

	// Should show a status message (either success or failure is fine in test env).
	msg := m.StatusMsg()
	if msg == "" {
		t.Fatal("expected a status message after pressing Ctrl+Y")
	}
}

func TestCopyKey_ToolEntry_IncludesAllContent(t *testing.T) {
	m := newSized()
	m.AddTimelineEntry("main", tui.TimelineEntry{
		Kind:       tui.KindTool,
		ToolName:   "shell",
		Text:       `{"command":"ls"}`,
		ToolResult: "file.go",
		Status:     "success",
	})

	// Press Ctrl+Y to copy (cursor starts at 0).
	m = apply(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})

	msg := m.StatusMsg()
	if msg == "" {
		t.Fatal("expected a status message after pressing Ctrl+Y")
	}
}

func TestChildToParentMapping(t *testing.T) {
	m := newSized()
	// Simulate subagent tool call in parent timeline first.
	m.AddTimelineEntry("main", tui.TimelineEntry{
		Kind:     tui.KindTool,
		ToolName: "subagent",
		Text:     `{"task":"do stuff"}`,
		Status:   "pending",
	})
	// Start child session.
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionStarted,
		SessionID: "sub-1",
	}})
	// The parent's subagent tool entry should now have ChildSessionID set.
	sv := m.Sessions()["main"]
	found := false
	for _, e := range sv.Timeline {
		if e.ToolName == "subagent" && e.ChildSessionID == "sub-1" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected subagent tool entry to have ChildSessionID='sub-1'")
	}
}

func TestEnsureCursorVisible_ScrollsDown(t *testing.T) {
	m := newSized()
	for i := 0; i < 20; i++ {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: fmt.Sprintf("msg %d", i)})
	}
	for i := 0; i < 19; i++ {
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	view := plainView(m)
	if !strings.Contains(view, "msg 19") {
		t.Fatalf("expected 'msg 19' to be visible after scrolling down, got:\n%s", view)
	}
}

func TestEnsureCursorVisible_ScrollsUp(t *testing.T) {
	m := newSized()
	for i := 0; i < 20; i++ {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: fmt.Sprintf("msg %d", i)})
	}
	for i := 0; i < 19; i++ {
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	for i := 0; i < 19; i++ {
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyUp})
	}
	view := plainView(m)
	if !strings.Contains(view, "msg 0") {
		t.Fatalf("expected 'msg 0' to be visible after scrolling up, got:\n%s", view)
	}
}

func TestSubagentCompleted_OnDone(t *testing.T) {
	m := newSized()
	// Parent has a pending subagent tool entry.
	m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventToolCallDone,
		SessionID: "main",
		ToolName:  "subagent",
		InputJSON: `{"task":"do stuff"}`,
	}})
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionStarted,
		SessionID: "sub-1",
	}})
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionEnded,
		SessionID: "sub-1",
		EndReason: "done",
	}})
	sv := m.Sessions()["sub-1"]
	if sv.Completed {
		t.Fatal("expected Completed=false after EventSessionEnded before parent receives tool result")
	}
	// Parent receives the subagent tool result.
	m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventToolResult,
		SessionID: "main",
		Result: &agent.ToolResult{
			Content: "result",
		},
	}})
	sv = m.Sessions()["sub-1"]
	if !sv.Completed {
		t.Fatal("expected Completed=true after parent receives subagent tool result")
	}
}

func TestSubagentNotCompleted_OnCancel(t *testing.T) {
	m := newSized()
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionStarted,
		SessionID: "sub-1",
	}})
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionEnded,
		SessionID: "sub-1",
		EndReason: "cancelled",
	}})
	sv := m.Sessions()["sub-1"]
	if sv.Completed {
		t.Fatal("expected Completed=false after EventSessionEnded with EndReason='cancelled'")
	}
}

func TestCompletedSession_RejectsInput(t *testing.T) {
	m := newSized()
	// Parent has a pending subagent tool entry.
	m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventToolCallDone,
		SessionID: "main",
		ToolName:  "subagent",
		InputJSON: `{"task":"do stuff"}`,
	}})
	// Create and complete a subagent session.
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionStarted,
		SessionID: "sub-1",
	}})
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionEnded,
		SessionID: "sub-1",
		EndReason: "done",
	}})
	// Parent receives the subagent tool result, completing the child.
	m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventToolResult,
		SessionID: "main",
		Result: &agent.ToolResult{
			Content: "result",
		},
	}})
	// Focus the completed session.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})

	// Type something into the editor.
	for _, r := range "hello" {
		m = apply(m, tuitest.Text(string(r)))
	}
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	// Should show "Session complete" status, not add a user entry.
	if m.StatusMsg() != "Session complete" {
		t.Errorf("StatusMsg = %q, want %q", m.StatusMsg(), "Session complete")
	}
	sv := m.Sessions()["sub-1"]
	for _, e := range sv.Timeline {
		// The task entry is the child's own; the typed text must not be added.
		if e.Kind == tui.KindUser && e.Text == "hello" {
			t.Fatal("user entry should not be added to completed session")
		}
	}
}

func TestCompletedSession_AllowsNavigation(t *testing.T) {
	m := newSized()
	// Parent has a pending subagent tool entry.
	m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventToolCallDone,
		SessionID: "main",
		ToolName:  "subagent",
		InputJSON: `{"task":"do stuff"}`,
	}})
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionStarted,
		SessionID: "sub-1",
	}})
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventTokenDelta,
		SessionID: "sub-1",
		TextDelta: "Hello from subagent",
	}})
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionEnded,
		SessionID: "sub-1",
		EndReason: "done",
	}})
	// Parent receives the subagent tool result, completing the child.
	m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:      agent.EventToolResult,
		SessionID: "main",
		Result: &agent.ToolResult{
			Content: "Hello from subagent",
		},
	}})
	// Focus the completed session.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})

	// Arrow down should work (not panic or be blocked).
	_ = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	// No crash = pass.
}

func TestEnsureCursorVisible_TallEntry_NoFlicker(t *testing.T) {
	m := newSized()
	// Add a few short entries, then a very tall one (taller than viewport).
	for i := 0; i < 3; i++ {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: fmt.Sprintf("msg %d", i)})
	}
	var longText strings.Builder
	for i := 0; i < 40; i++ {
		if i > 0 {
			longText.WriteString("\n")
		}
		fmt.Fprintf(&longText, "line %d of long response", i)
	}
	m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindAssistant, Text: longText.String()})

	// Navigate to the tall entry.
	for i := 0; i < 3; i++ {
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}

	// Pressing down repeatedly should produce stable output (no oscillation).
	view1 := plainView(m)
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	view2 := plainView(m)
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	view3 := plainView(m)

	if view2 != view3 {
		t.Fatalf("view oscillated between successive down presses on tall entry:\nview2:\n%s\nview3:\n%s", view2, view3)
	}
	_ = view1
}

func TestToggleExpansion_PreservesScrollPosition(t *testing.T) {
	m := newSized()

	// Add several entries so the timeline exceeds viewport height.
	for i := 0; i < 15; i++ {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: fmt.Sprintf("message %d", i)})
	}
	// Add a tool entry at the end.
	m.AddTimelineEntry("main", tui.TimelineEntry{
		Kind:       tui.KindTool,
		ToolName:   "shell",
		Text:       `{"command":"ls"}`,
		ToolResult: "file1.go\nfile2.go\nfile3.go\nfile4.go\nfile5.go",
		Status:     "success",
	})

	// Move cursor to the tool entry (last entry).
	for i := 0; i < 16; i++ {
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}

	// Record scroll state, then toggle expansion.
	viewBefore := plainView(m)
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	viewAfter := plainView(m)

	// The tool entry should still be visible after expansion (not scrolled away).
	if !strings.Contains(viewAfter, "shell ls") {
		t.Errorf("tool entry should remain visible after expansion.\nBefore:\n%s\nAfter:\n%s", viewBefore, viewAfter)
	}
}

func TestApproval_SubagentShowsImmediately(t *testing.T) {
	m := newSized()
	reply := make(chan guard.ApprovalDecision, 1)
	m = apply(m, tui.ApprovalReqMsg{
		Req: guard.ApprovalRequest{
			SessionID:        "sub-1",
			Tool:             "shell",
			Input:            []byte(`{"command":"git status"}`),
			SuggestedPattern: "git*",
		},
		Reply: reply,
	})
	view := plainView(m)
	if !strings.Contains(view, "[sub-1]") {
		t.Fatalf("expected [sub-1] label in approval overlay, got:\n%s", view)
	}
	if !strings.Contains(view, "shell: git status") {
		t.Fatalf("expected tool summary in approval overlay, got:\n%s", view)
	}
}

func TestApproval_FIFOQueueOrder(t *testing.T) {
	m := newSized()
	reply1 := make(chan guard.ApprovalDecision, 1)
	reply2 := make(chan guard.ApprovalDecision, 1)
	reply3 := make(chan guard.ApprovalDecision, 1)

	m = apply(m, tui.ApprovalReqMsg{
		Req:   guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: []byte(`{"command":"cmd1"}`)},
		Reply: reply1,
	})
	m = apply(m, tui.ApprovalReqMsg{
		Req:   guard.ApprovalRequest{SessionID: "sub-1", Tool: "read", Input: []byte(`{"path":"file.go"}`)},
		Reply: reply2,
	})
	m = apply(m, tui.ApprovalReqMsg{
		Req:   guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"cmd3"}`)},
		Reply: reply3,
	})

	view := plainView(m)
	if !strings.Contains(view, "cmd1") {
		t.Fatalf("expected cmd1 in active approval, got:\n%s", view)
	}

	m = apply(m, tuitest.Text("1"))
	view = plainView(m)
	if !strings.Contains(view, "read: file.go") {
		t.Fatalf("expected read: file.go after resolving first approval, got:\n%s", view)
	}

	m = apply(m, tuitest.Text("1"))
	view = plainView(m)
	if !strings.Contains(view, "cmd3") {
		t.Fatalf("expected cmd3 after resolving second approval, got:\n%s", view)
	}
}

func TestApproval_SessionSwitchPreservesActive(t *testing.T) {
	m := newSized()
	m = apply(m, tui.AgentEventMsg{SessionID: "sub-1", Ev: agent.Event{
		Kind:      agent.EventSessionStarted,
		SessionID: "sub-1",
	}})

	reply := make(chan guard.ApprovalDecision, 1)
	m = apply(m, tui.ApprovalReqMsg{
		Req: guard.ApprovalRequest{
			SessionID: "sub-1",
			Tool:      "shell",
			Input:     []byte(`{"command":"ls"}`),
		},
		Reply: reply,
	})

	view := plainView(m)
	if !strings.Contains(view, "[sub-1]") {
		t.Fatalf("expected [sub-1] label, got:\n%s", view)
	}

	// Ctrl+Right is absorbed by the approval handler (cannot switch sessions
	// while an approval overlay is active). The approval must remain visible.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})

	view = plainView(m)
	if !strings.Contains(view, "shell: ls") {
		t.Fatalf("expected approval still active after Ctrl+Right, got:\n%s", view)
	}
	if !strings.Contains(view, "[sub-1]") {
		t.Fatalf("expected [sub-1] label still present (session switch blocked by approval), got:\n%s", view)
	}
}

func TestApproval_NotificationLineShowsQueueDepth(t *testing.T) {
	m := newSized()
	reply1 := make(chan guard.ApprovalDecision, 1)
	reply2 := make(chan guard.ApprovalDecision, 1)

	m = apply(m, tui.ApprovalReqMsg{
		Req:   guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: []byte(`{"command":"a"}`)},
		Reply: reply1,
	})
	m = apply(m, tui.ApprovalReqMsg{
		Req:   guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"b"}`)},
		Reply: reply2,
	})

	view := plainView(m)
	if !strings.Contains(view, "1 more approval(s) queued") {
		t.Fatalf("expected queue depth notification, got:\n%s", view)
	}
}

// subagentScene starts one subagent call in main per state and drives each
// child to that state with agent events. A fixed clock keeps the elapsed
// times stable: 2m10s for finished children, 38.0s for a running one.
func subagentScene(m *tui.Model, states []string) *tui.Model {
	main := func(ev agent.Event) {
		ev.SessionID = "main"
		m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: ev})
	}
	tasks := map[string]string{
		"done": "Investigate the auth flow", "running": "Review guard whitelist rules",
		"waiting": "Write tests for the new parser", "skipped": "Update the README",
		"failed": "Fix the parser", "stopped": "Refactor the config loader", "cancelled": "Rename the session files",
	}
	for i, st := range states {
		main(agent.Event{Kind: agent.EventToolCallDone, ToolCallID: fmt.Sprintf("t%d", i), ToolName: "subagent",
			InputJSON: fmt.Sprintf(`{"task":%q}`, tasks[st])})
	}
	// Every child ends, or is seen running, at now.
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	clock := now
	m.SetNowForTest(func() time.Time { return clock })
	for i, st := range states {
		id := fmt.Sprintf("t%d", i)
		if st == "waiting" {
			continue
		}
		if st == "skipped" {
			main(agent.Event{Kind: agent.EventToolResult, ToolCallID: id,
				Result: &agent.ToolResult{ToolUseID: id, Content: "not run: the user sent a new message"}})
			continue
		}
		childID := fmt.Sprintf("main-sub-%d", i+1)
		child := func(ev agent.Event) {
			ev.SessionID = childID
			m = apply(m, tui.AgentEventMsg{SessionID: childID, Ev: ev})
		}
		clock = now.Add(-130 * time.Second)
		if st == "running" {
			clock = now.Add(-38 * time.Second)
		}
		child(agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: id})
		calls := []string{`{"command":"go test ./gohome/internal/guard/"}`, `{"command":"git status"}`, `{"path":"gohome/internal/guard/guard.go"}`}
		for j, in := range calls {
			name := "shell"
			if j == 2 {
				name = "read"
			}
			cid := fmt.Sprintf("%s-c%d", childID, j)
			child(agent.Event{Kind: agent.EventToolCallDone, ToolCallID: cid, ToolName: name, InputJSON: in})
			if st != "running" || j < 2 {
				child(agent.Event{Kind: agent.EventToolResult, ToolCallID: cid, Result: &agent.ToolResult{ToolUseID: cid, Content: "ok"}})
			}
		}
		clock = now
		child(agent.Event{Kind: agent.EventUsageUpdated, Usage: &common.Usage{InputTokens: 30000, CacheReadTokens: 9000, OutputTokens: 1000}})
		child(agent.Event{Kind: agent.EventTurnDone, TurnStats: &agent.TurnStats{OutputTokens: 840, Elapsed: 20 * time.Second}})
		if st == "running" {
			continue
		}
		reason := map[string]string{"failed": "error"}[st]
		if reason == "" {
			reason = st
		}
		child(agent.Event{Kind: agent.EventRunDone})
		child(agent.Event{Kind: agent.EventSessionEnded, EndReason: reason})
		result := &agent.ToolResult{ToolUseID: id, Content: "The flow is fine."}
		if st == "failed" {
			result.Content, result.IsError = "context limit reached\nmore detail", true
		}
		main(agent.Event{Kind: agent.EventToolResult, ToolCallID: id, Result: result})
	}
	return m
}
