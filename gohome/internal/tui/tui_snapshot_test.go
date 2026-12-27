package tui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

const snapshotW = 80
const snapshotH = 24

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

func snapshotView(m *tui.Model) string {
	return tuitest.NoColor(m.View().Content)
}

func plainView(m *tui.Model) string {
	return tui.StripAnsi(m.View().Content)
}

func apply(m *tui.Model, msg tea.Msg) *tui.Model {
	nm, _ := m.Update(msg)
	return nm.(*tui.Model)
}

var sceneClock = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func newModel(fe *tui.Frontend) *tui.Model {
	m := tui.New(fe, "")
	m.SetNowForTest(func() time.Time { return sceneClock })
	return m
}

func sizedModel(w, h int) *tui.Model {
	return apply(newModel(nil), tea.WindowSizeMsg{Width: w, Height: h})
}

func newSized() *tui.Model { return sizedModel(snapshotW, snapshotH) }

type scene = func(*tui.Model) *tui.Model

func entries(es ...tui.TimelineEntry) scene {
	return func(m *tui.Model) *tui.Model {
		for _, e := range es {
			m.AddTimelineEntry("main", e)
		}
		return m
	}
}

func sendEv(m *tui.Model, sid string, evs ...agent.Event) *tui.Model {
	for _, ev := range evs {
		m = apply(m, tui.NewAgentEvent(sid, ev))
	}
	return m
}

func sendReq(m *tui.Model, req guard.ApprovalRequest) (*tui.Model, chan guard.ApprovalDecision) {
	reply := make(chan guard.ApprovalDecision, 1)
	return apply(m, tui.ApprovalReqOn(req, reply)), reply
}

func completedChild(m *tui.Model, task, text string) *tui.Model {
	m = sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", InputJSON: fmt.Sprintf(`{"task":%q}`, task)})
	m = sendEv(m, "sub-1",
		agent.Event{Kind: agent.EventSessionStarted},
		agent.Event{Kind: agent.EventTokenDelta, TextDelta: text},
		agent.Event{Kind: agent.EventTurnDone},
		agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	return sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{Content: text}})
}

const previewEditInput = `{"path":"testdata/preview_edit.txt","old_string":"\tif p.Parse() != nil {","new_string":"\tif _, err := p.Parse(); err != nil {"}`

var subagentArgsReq = guard.ApprovalRequest{SessionID: "main", Tool: "subagent",
	Input: []byte(`{"task":"Check the release notes","system_prompt":"You are a release checker.\nRead every file in docs/ and report what is out of date.","resume_id":"main-sub-2","depth":3}`)}

func TestSnapshots(t *testing.T) {
	snapAt := func(name string, w, h int, build scene) {
		t.Run(name, func(t *testing.T) {
			golden.RequireEqual(t, []byte(snapshotView(build(sizedModel(w, h)))))
		})
	}
	snap := func(name string, build scene) { snapAt(name, snapshotW, snapshotH, build) }

	snap("empty_initial_view", entries())

	snap("editor_clipboard_path", fcPasteImage)

	snap("clipboard_empty_status", func(m *tui.Model) *tui.Model {
		m.SetClipboardReader(func(context.Context) (clip.Content, error) { return clip.Content{}, clip.ErrEmpty })
		_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
		return apply(m, cmd())
	})

	snap("after_user_message", entries(tui.TimelineEntry{Kind: tui.KindUser, Text: "hello world"}))

	snap("user_message_with_images", entries(tui.TimelineEntry{Kind: tui.KindUser, Text: "what is wrong with these?",
		Images: []string{"[image: error.png 800x600]", "[image: photo.jpg 1568x1045] (resized from 4032x2688)"}}))

	snap("after_assistant_turn", func(m *tui.Model) *tui.Model {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "what is 2+2?"})
		return sendEv(m, "main",
			agent.Event{Kind: agent.EventTokenDelta, TextDelta: "The answer is 4."},
			agent.Event{Kind: agent.EventTurnDone},
			agent.Event{Kind: agent.EventRunDone})
	})

	for _, c := range []struct {
		name string
		req  guard.ApprovalRequest
		more []any
	}{
		{"with_approval_prompt", guard.ApprovalRequest{
			SessionID: "main", Tool: "shell", Input: []byte(`{"command":"ls -la"}`), SuggestedPattern: "ls*"}, nil},
		{"approval_prompt_with_dir", guard.ApprovalRequest{
			SessionID: "main", Tool: "shell", Input: []byte(`{"command":"go test ./..."}`),
			SuggestedPattern: "go test*", Dir: "/home/u/proj/gohome"}, nil},
		{"config_write_approval_prompt", guard.ApprovalRequest{
			SessionID: "main", Tool: "write", Input: []byte(`{"path":"/home/u/.gohome/settings.json","content":"{}"}`),
			ConfigWrite: true}, nil},
		{"edit_approval_preview", guard.ApprovalRequest{
			SessionID: "main", Tool: "edit", Input: []byte(previewEditInput)}, nil},
		{"edit_approval_preview_subagent", guard.ApprovalRequest{
			SessionID: "sub-1", Tool: "edit", Input: []byte(previewEditInput)}, nil},
		{"write_approval_new_file", guard.ApprovalRequest{
			SessionID: "main", Tool: "write",
			Input: []byte(`{"path":"/nowhere/errors.go","content":"package parser\n\nimport \"fmt\"\n\ntype E struct {\n\tLine int\n}\n\nfunc (e E) Error() string {\n\treturn fmt.Sprint(e.Line)\n}\n"}`)}, nil},
		{"subagent_approval_args", subagentArgsReq, nil},
		{"subagent_approval_args_all", subagentArgsReq, []any{tuitest.Text("v")}},
		{"web_fetch_approval_prompt", guard.ApprovalRequest{
			SessionID: "main", Tool: "web_fetch", Input: []byte(`{"url":"https://example.com/docs"}`),
			SuggestedPattern: "example.com"}, nil},
		{"auto_reason_approval_prompt", guard.ApprovalRequest{
			SessionID: "main", Tool: "shell", Input: []byte(`{"command":"rm -rf .git"}`),
			AutoReason: "deletes the .git directory"}, nil},
		{"auto_error_approval_prompt", guard.ApprovalRequest{
			SessionID: "main", Tool: "shell", Input: []byte(`{"command":"make deploy"}`), SuggestedPattern: "^make",
			AutoError: "no answer from local-openai within 30s; raise autoMode.timeoutMs"}, nil},
		{"sudo_approval_prompt", guard.ApprovalRequest{
			SessionID: "main", Tool: "shell", Input: []byte(`{"command":"sudo apt install vim"}`),
			SuggestedPattern: "^sudo", NeedsSudoPassword: true}, nil},
		{"sudo_password_dialog", guard.ApprovalRequest{
			SessionID: "main", Tool: "shell", Input: []byte(`{"command":"sudo apt install vim"}`),
			SuggestedPattern: "^sudo", NeedsSudoPassword: true}, []any{tuitest.Text("1"), tuitest.Text("pw")}},
		{"sudo_password_dialog_subagent", guard.ApprovalRequest{
			SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"sudo systemctl restart nginx"}`),
			SuggestedPattern: "^sudo", NeedsSudoPassword: true}, []any{tuitest.Text("1")}},
		{"with_cross_session_approval", guard.ApprovalRequest{
			SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"git status"}`), SuggestedPattern: "git*"}, nil},
	} {
		snap(c.name, fcApproval(c.req, c.more...))
	}

	snap("background_menu", fcBackgroundMenu(false))
	snap("background_menu_deny_greyed", fcBackgroundMenu(true))

	snap("viewer_running", fcViewer(tui.ViewerRunning, ""))
	snap("viewer_stopping", fcViewer(tui.ViewerRunning, "s1"))
	snap("viewer_parked", fcViewer(tui.ViewerParked, ""))
	snap("viewer_finished", fcViewer(tui.ViewerFinished, ""))
	snap("viewer_lost", fcViewer(tui.ViewerLost, ""))
	snap("viewer_confirm_stop", fcViewer(tui.ViewerRunning, "s"))
	snap("viewer_confirm_quit", fcViewer(tui.ViewerRunning, "q"))
	snapAt("viewer_running_narrow", 40, snapshotH, fcViewer(tui.ViewerRunning, ""))

	for _, c := range []struct {
		name string
		w, h int
		sid  string
		qs   []tools.Question
		keys []tea.Msg
	}{
		{"question_single", 80, 24, "main", fcQuestions[:1], nil},
		{"question_own_answer", 80, 24, "main", fcQuestions[:1], []tea.Msg{fcRunes("3"), fcRunes("DuckDB, we already ship it")}},
		{"question_pick_any", 80, 24, "main", fcQuestions, []tea.Msg{fcRunes("1"), fcRunes("1"), fcRunes("2")}},
		{"question_text", 80, 24, "main", fcQuestions, []tea.Msg{fcRunes("1"), fcRunes("1"), fcRunes("2"), fcKeyEnter, fcRunes("user_sessions")}},
		{"question_review", 80, 24, "main", fcQuestions, []tea.Msg{fcRunes("1"), fcRunes("1"), fcRunes("2"), fcKeyEnter, fcKeyEnter}},
		{"question_narrow", 40, 24, "main", fcQuestions, nil},
		{"question_short", 80, 9, "main", fcQuestions[1:2], []tea.Msg{fcRunes("3")}},
		{"question_subagent", 80, 24, "sub-1", fcQuestions[:1], nil},
	} {
		snapAt(c.name, c.w, c.h, fcQuestion(c.sid, c.qs, c.keys...))
	}

	snap("question_entry", entries(fcQuestionEntry))

	snap("with_subagent_strip", func(m *tui.Model) *tui.Model {
		return sendEv(m, "sub1", agent.Event{Kind: agent.EventSessionStarted})
	})

	snap("subagent_lifecycle", func(m *tui.Model) *tui.Model {
		m = sendEv(m, "sub-1",
			agent.Event{Kind: agent.EventSessionStarted},
			agent.Event{Kind: agent.EventThinkingDelta, ThinkingDelta: "Let me investigate..."},
			agent.Event{Kind: agent.EventThinkingDone},
			agent.Event{Kind: agent.EventTokenDelta, TextDelta: "This is a Go project."},
			agent.Event{Kind: agent.EventTurnDone, StopReason: "end_turn"},
			agent.Event{Kind: agent.EventSessionEnded})
		return sendEv(m, "main", agent.Event{Kind: agent.EventRunDone})
	})

	snap("with_tokens_overlay", func(m *tui.Model) *tui.Model {
		m.SetActiveModel("", "claude-3-5-sonnet", 100000)
		m = sendEv(m, "main", agent.Event{Kind: agent.EventUsageUpdated, Usage: &common.Usage{
			InputTokens: 5000, OutputTokens: 1000, CacheReadTokens: 200, CacheWriteTokens: 50,
		}})
		m.OpenTokensOverlay()
		return m
	})

	snap("with_help_overlay", func(m *tui.Model) *tui.Model {
		m.OpenHelpOverlay()
		return m
	})

	object := func(s string) map[string]json.RawMessage {
		var o map[string]json.RawMessage
		if err := json.Unmarshal([]byte(s), &o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	wizardCurrent := object(`{"defaultModel": "local", "modelConfig": {"local": {"wire": "openai",
		"baseURL": "http://192.168.1.20:8000/v1", "modelName": "qwen3", "contextWindow": 128000, "reasoningEffort": "high"}},
		"theme": {"selection": "teal"}}`)
	for _, c := range []struct {
		name   string
		enters int
	}{
		{"wizard_keep_current", 1},
		{"wizard_openai_reasoning", 6},
		{"wizard_theme", 12},
	} {
		snap(c.name, func(m *tui.Model) *tui.Model {
			m.ShowStartupWizard(tui.WizardOptions{Path: t.TempDir() + "/s.json", Current: wizardCurrent}, nil, nil)
			for range c.enters {
				m = apply(m, fcKeyEnter)
			}
			return m
		})
	}

	snap("wizard_repair_banner", fcRepairWizard(wizardCurrent))
	snap("with_systemprompt_overlay", fcSystemPrompt)

	configEditor := func(m *tui.Model, project string) *tui.Model {
		return fcConfigEditor(tui.ConfigFiles{
			GlobalPath: "~/.gohome/settings.json", ProjectPath: "./.gohome/settings.json",
			Global: object(`{"defaultModel":"claude","contextCritPct":0.90,"modelConfig":{
				"claude":{"wire":"anthropic","baseURL":"https://api.anthropic.com","modelName":"claude-sonnet-5-5","contextWindow":200000},
				"local-qwen":{"wire":"openai","baseURL":"http://localhost:8000/v1","modelName":"qwen3-32b","contextWindow":131072}}}`),
			Project: object(project),
		})(m)
	}
	moveTo := func(m *tui.Model, label string) *tui.Model {
		for range 60 {
			if strings.Contains(plainView(m), "▸ "+label) {
				return m
			}
			m = apply(m, fcKeyDown)
		}
		panic("row not reached: " + label)
	}
	snap("config_editor_global", func(m *tui.Model) *tui.Model { return configEditor(m, `{}`) })
	snap("config_editor_project", func(m *tui.Model) *tui.Model {
		m = configEditor(m, `{"shellTimeoutMs":60000,"modelConfig":{"local-qwen":{"contextWindow":65536}}}`)
		return apply(m, tea.KeyPressMsg{Code: tea.KeyTab})
	})
	snap("config_editor_edit_error", func(m *tui.Model) *tui.Model {
		m = moveTo(configEditor(m, `{}`), "contextWarnPct")
		m = apply(m, fcKeyEnter)
		for range 4 {
			m = apply(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		return apply(m, tuitest.Text("0.95"))
	})
	snap("config_editor_model", func(m *tui.Model) *tui.Model {
		m = configEditor(m, `{}`)
		m = moveTo(m, "claude")
		return apply(m, fcKeyEnter)
	})
	snap("config_editor_save_dialog", func(m *tui.Model) *tui.Model {
		m = moveTo(configEditor(m, `{}`), "cacheSudoPassword")
		m = apply(m, fcKeyEnter)
		m = moveTo(m, "shellTimeoutMs")
		m = apply(m, fcKeyEnter)
		for range 6 {
			m = apply(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		m = apply(m, tuitest.Text("30000"))
		m = apply(m, fcKeyEnter)
		return apply(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	})

	snap("skills_overlay", fcSkills)

	snap("palette_with_skill", func(m *tui.Model) *tui.Model {
		m.SetSkillNames([]string{"release-notes", "review"})
		return apply(m, tuitest.Text("/re"))
	})

	snap("completed_subagent_view", func(m *tui.Model) *tui.Model {
		m = completedChild(m, "investigate", "Subagent result text.")
		m = sendEv(m, "main", agent.Event{Kind: agent.EventRunDone})
		return apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	})

	snap("resume_list_live_session", func(m *tui.Model) *tui.Model {
		now := time.Now()
		m.SetSlashCallbacks(tui.SlashCallbacks{ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{
				{ID: "aaa", Title: "fix the failing test in parser_test.go, then run the linter", LastActive: now.Add(-150 * time.Minute), Live: true},
				{ID: "bbb", Title: "add a /tokens overlay", LastActive: now.Add(-84 * time.Hour)},
			}, nil
		}})
		return typeAndEnter(m, "/resume")
	})

	snap("resumed_subagent_view", func(m *tui.Model) *tui.Model {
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
		return apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	})

	snap("resumed_skill_block", func(m *tui.Model) *tui.Model {
		m.LoadResumedSession("main", []common.Message{
			{Role: common.RoleUser, Content: []common.Block{
				{Kind: common.BlockText, Text: skills.MarkBlock(skills.UserMarker, "release-notes", "<skill name=\"release-notes\">the skill text</skill>")},
				{Kind: common.BlockText, Text: "/release-notes for v1"},
			}},
			{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "Here are the notes."}}},
		}, nil)
		return m
	})

	t.Run("status_bar_narrow_child", func(t *testing.T) {
		m := newSized()
		m.SetGitBranch("feat/ui-ux-refresh")
		m.SetHomeDir("/Users/dev")
		m.SetCWD("/Users/dev/projects/GoHome")
		m.SetActiveModel("local-coder", "qwen3-coder-30b-a3b-instruct", 200000)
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

	snap("tool_output_preview", entries(tui.TimelineEntry{
		Kind:     tui.KindTool,
		ToolName: "shell",
		Text:     `{"command":"find . -name '*.go'"}`,
		ToolResult: "cmd/main.go\ninternal/agent/agent.go\ninternal/tui/model.go\n" +
			"internal/tui/chat.go\ninternal/tools/shell.go\ninternal/guard/guard.go",
		Status: "success",
	}))

	snap("tool_output_preview_single_line", entries(tui.TimelineEntry{
		Kind:       tui.KindTool,
		ToolName:   "shell",
		Text:       `{"command":"echo hello"}`,
		ToolResult: "hello",
		Status:     "success",
	}))

	snap("tool_output_preview_long_line", entries(tui.TimelineEntry{
		Kind:       tui.KindTool,
		ToolName:   "shell",
		Text:       `{"command":"cat app.min.js"}`,
		ToolResult: "one\ntwo\n" + strings.Repeat("function(){return 1};", 200) + "\nexit status 1",
		Status:     "error",
	}, tui.TimelineEntry{
		Kind:       tui.KindTool,
		ToolName:   "web_fetch",
		Text:       `{"url":"https://example.com"}`,
		ToolResult: "web_fetch: could not read the page: the server closed the connection before the reply was complete, after 3 attempts",
		Status:     "error",
	}))

	snap("read_tool_image", func(m *tui.Model) *tui.Model {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "what does docs/shot.png show?"})
		return sendEv(m, "main",
			agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "read", InputJSON: `{"path":"docs/shot.png"}`},
			agent.Event{Kind: agent.EventToolResult, ToolCallID: "t1", Result: &agent.ToolResult{ToolUseID: "t1",
				Content: "Image: docs/shot.png (1568x500, resized from 3136x1000)", Duration: 40 * time.Millisecond}})
	})

	snap("vision_notice", func(m *tui.Model) *tui.Model {
		return sendEv(m, "main", agent.Event{Kind: agent.EventNotice,
			Notice: "Vision support not detected for Studio-General. Images may be ignored or rejected."})
	})

	for _, c := range []struct {
		name   string
		result *agent.ToolResult
	}{
		{"edit_tool_diff_pending", nil},
		{"edit_tool_diff_success", &agent.ToolResult{Content: `edit: replaced 1 occurrence(s) in "test.go"`}},
		{"edit_tool_diff_denied", &agent.ToolResult{Content: "denied", IsError: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newSized()
			leave := enterDir(t, t.TempDir())
			defer leave()
			if err := os.WriteFile("test.go", []byte("line1\nline2\nfunc Old() {\nline4\nline5\n"), 0644); err != nil {
				t.Fatal(err)
			}
			m = sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "edit",
				InputJSON: `{"path":"test.go","old_string":"func Old() {","new_string":"func New() {"}`})
			if c.result != nil {
				m = sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: c.result})
			}
			view := snapshotView(m)
			leave()
			golden.RequireEqual(t, []byte(view))
		})
	}

	snap("subagent_lines_states", subagentScene("done", "running", "waiting", "skipped"))
	snap("subagent_lines_ended", subagentScene("failed", "stopped", "cancelled"))
	snapAt("subagent_lines_narrow", 44, snapshotH, subagentScene("done", "running"))

	snap("assistant_tab_indented_code", entries(tui.TimelineEntry{
		Kind: tui.KindAssistant,
		Text: "```go\nfunc main() {\n\tif true {\n\t\tfmt.Println(\"hi\")\n\t}\n}\n```",
	}))
}

func TestChildToParentMapping(t *testing.T) {
	m := newSized()
	m.AddTimelineEntry("main", tui.TimelineEntry{
		Kind:     tui.KindTool,
		ToolName: "subagent",
		Text:     `{"task":"do stuff"}`,
		Status:   "pending",
	})
	m = sendEv(m, "sub-1", agent.Event{Kind: agent.EventSessionStarted})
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
		m = apply(m, fcKeyDown)
	}
	requireView(t, m, "msg 19")
}

func TestEnsureCursorVisible_ScrollsUp(t *testing.T) {
	m := newSized()
	for i := 0; i < 20; i++ {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: fmt.Sprintf("msg %d", i)})
	}
	for i := 0; i < 19; i++ {
		m = apply(m, fcKeyDown)
	}
	for i := 0; i < 19; i++ {
		m = apply(m, fcKeyUp)
	}
	requireView(t, m, "msg 0")
}

func TestSubagentCompleted_OnDone(t *testing.T) {
	m := newSized()
	m = sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", InputJSON: `{"task":"do stuff"}`})
	m = sendEv(m, "sub-1",
		agent.Event{Kind: agent.EventSessionStarted},
		agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	if m.Sessions()["sub-1"].Completed {
		t.Fatal("expected Completed=false after EventSessionEnded before parent receives tool result")
	}
	m = sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{Content: "result"}})
	if !m.Sessions()["sub-1"].Completed {
		t.Fatal("expected Completed=true after parent receives subagent tool result")
	}
}

func TestSubagentNotCompleted_OnCancel(t *testing.T) {
	m := newSized()
	m = sendEv(m, "sub-1",
		agent.Event{Kind: agent.EventSessionStarted},
		agent.Event{Kind: agent.EventSessionEnded, EndReason: "cancelled"})
	if m.Sessions()["sub-1"].Completed {
		t.Fatal("expected Completed=false after EventSessionEnded with EndReason='cancelled'")
	}
}

func TestCompletedSession_RejectsInput(t *testing.T) {
	m := completedChild(newSized(), "do stuff", "result")
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})

	for _, r := range "hello" {
		m = apply(m, tuitest.Text(string(r)))
	}
	m = apply(m, fcKeyEnter)

	if m.EditorValue() != "" || !strings.Contains(plainView(m), "[Session complete]") {
		t.Errorf("editor = %q, want no text and the session shown as complete", m.EditorValue())
	}
	for _, e := range m.Sessions()["sub-1"].Timeline {
		if e.Kind == tui.KindUser && e.Text == "hello" {
			t.Fatal("user entry should not be added to completed session")
		}
	}
}

func TestCompletedSession_AllowsNavigation(t *testing.T) {
	m := completedChild(newSized(), "do stuff", "Hello from subagent")
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	if m.Focused() != "sub-1" {
		t.Fatalf("focused = %q, want sub-1", m.Focused())
	}

	_ = apply(m, fcKeyDown)
}

func TestEnsureCursorVisible_TallEntry_NoFlicker(t *testing.T) {
	m := newSized()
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

	for i := 0; i < 3; i++ {
		m = apply(m, fcKeyDown)
	}

	m = apply(m, fcKeyDown)
	view2 := plainView(m)
	m = apply(m, fcKeyDown)
	view3 := plainView(m)

	if view2 != view3 {
		t.Fatalf("view oscillated between successive down presses on tall entry:\nview2:\n%s\nview3:\n%s", view2, view3)
	}
}

func TestToggleExpansion_PreservesScrollPosition(t *testing.T) {
	m := newSized()

	for i := 0; i < 15; i++ {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: fmt.Sprintf("message %d", i)})
	}
	m.AddTimelineEntry("main", tui.TimelineEntry{
		Kind:       tui.KindTool,
		ToolName:   "shell",
		Text:       `{"command":"ls"}`,
		ToolResult: "file1.go\nfile2.go\nfile3.go\nfile4.go\nfile5.go",
		Status:     "success",
	})

	for i := 0; i < 16; i++ {
		m = apply(m, fcKeyDown)
	}

	viewBefore := plainView(m)
	m = apply(m, fcKeyEnter)
	viewAfter := plainView(m)

	if !strings.Contains(viewAfter, "shell ls") {
		t.Errorf("tool entry should remain visible after expansion.\nBefore:\n%s\nAfter:\n%s", viewBefore, viewAfter)
	}
}

func TestApproval_SubagentShowsImmediately(t *testing.T) {
	m, _ := sendReq(newSized(), guard.ApprovalRequest{
		SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"git status"}`), SuggestedPattern: "git*",
	})
	requireView(t, m, "◐ a subagent ━━")
	requireView(t, m, "$ git status")
}

func TestApproval_FIFOQueueOrder(t *testing.T) {
	m := newSized()
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: []byte(`{"command":"cmd1"}`)})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "read", Input: []byte(`{"path":"file.go"}`)})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"cmd3"}`)})

	requireView(t, m, "cmd1")

	m = apply(m, tuitest.Text("1"))
	requireView(t, m, "Allow this read call?")

	m = apply(m, tuitest.Text("1"))
	requireView(t, m, "cmd3")
}

func TestApproval_SessionSwitchPreservesActive(t *testing.T) {
	m := sendEv(newSized(), "sub-1", agent.Event{Kind: agent.EventSessionStarted})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"ls"}`)})

	requireView(t, m, "◐ a subagent ━━")

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})

	requireView(t, m, "$ ls")
	requireView(t, m, "◐ a subagent ━━")
}

func TestApproval_ShowsQueueDepth(t *testing.T) {
	m := newSized()
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: []byte(`{"command":"a"}`)})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"b"}`)})

	requireView(t, m, "+1 waiting ━━")
}

func subagentScene(states ...string) scene {
	return func(m *tui.Model) *tui.Model { return drawSubagents(m, states) }
}

func drawSubagents(m *tui.Model, states []string) *tui.Model {
	main := func(ev agent.Event) { m = sendEv(m, "main", ev) }
	tasks := map[string]string{
		"done": "Investigate the auth flow", "running": "Review guard whitelist rules",
		"waiting": "Write tests for the new parser", "skipped": "Update the README",
		"failed": "Fix the parser", "stopped": "Refactor the config loader", "cancelled": "Rename the session files",
		"parked": "Remove the old config files",
	}
	for i, st := range states {
		main(agent.Event{Kind: agent.EventToolCallDone, ToolCallID: fmt.Sprintf("t%d", i), ToolName: "subagent",
			InputJSON: fmt.Sprintf(`{"task":%q}`, tasks[st])})
	}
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
				Result: &agent.ToolResult{ToolUseID: id, Content: "not run: the user sent a new message", IsError: true, Skip: common.SkipSteered}})
			continue
		}
		childID := fmt.Sprintf("main-sub-%d", i+1)
		child := func(ev agent.Event) { m = sendEv(m, childID, ev) }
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
			if (st != "running" && st != "parked") || j < 2 {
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
		if st == "parked" {
			continue
		}
		result := &agent.ToolResult{ToolUseID: id, Content: "The flow is fine."}
		if st == "failed" {
			result.Content, result.IsError = "context limit reached\nmore detail", true
		}
		main(agent.Event{Kind: agent.EventToolResult, ToolCallID: id, Result: result})
	}
	return m
}

func fcBackgroundMenu(yolo bool) scene {
	return func(m *tui.Model) *tui.Model {
		m.SetSlashCallbacks(tui.SlashCallbacks{Background: func(tui.BackgroundPolicy, []agent.UserInput) error { return nil }})
		m.SetYolo(yolo)
		m = typeAndEnter(m, "fix the tests")
		return apply(m, tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	}
}

func fcViewer(state tui.ViewerState, keys string) scene {
	return func(m *tui.Model) *tui.Model {
		open := common.Block{Kind: common.BlockToolUse, ToolUseID: "t1", ToolName: "shell", InputJSON: `{"command":"rm -rf build/"}`}
		history := []common.Message{
			{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "clean up and build again"}}},
			{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "I'll remove the old build first."}, open}},
		}
		st := tui.ViewerStatus{State: state, LastActivity: sceneClock.Add(-12 * time.Second), PID: 48213, Policy: "park", History: history}
		switch state {
		case tui.ViewerParked:
			st.ParkedCall = "shell: rm -rf build/"
		case tui.ViewerFinished:
			st.History = append(st.History, common.Message{Role: common.RoleTool, Content: []common.Block{
				{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "ok"}}})
		case tui.ViewerLost:
			st.History = append(st.History, common.Message{Role: common.RoleTool, Content: []common.Block{
				{Kind: common.BlockToolResult, ToolUseID: "t1", ResultText: "skipped: no result recorded", IsError: true}}})
		}
		m.StartViewer("20261206-095500-a1b2", tui.ViewerCallbacks{
			Poll: func() (tui.ViewerStatus, error) { return st, nil },
			Stop: func() error { return nil },
		}, st)
		for _, k := range keys {
			m = apply(m, tuitest.Text(string(k)))
		}
		return m
	}
}
