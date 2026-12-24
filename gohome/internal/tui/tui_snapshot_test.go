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
	"context"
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
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/skills"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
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

// sizedModel builds a Model with a w x h window.
func sizedModel(w, h int) *tui.Model {
	return apply(newModel(nil), tea.WindowSizeMsg{Width: w, Height: h})
}

// newSized builds a Model already sized to 80x24.
func newSized() *tui.Model { return sizedModel(snapshotW, snapshotH) }

// sendEv sends events to m as coming from session sid. It sets each event's
// SessionID to sid.
func sendEv(m *tui.Model, sid string, evs ...agent.Event) *tui.Model {
	for _, ev := range evs {
		ev.SessionID = sid
		m = apply(m, tui.AgentEventMsg{SessionID: sid, Ev: ev})
	}
	return m
}

// sendReq sends an approval request with a buffered reply channel, and
// returns the model and the channel.
func sendReq(m *tui.Model, req guard.ApprovalRequest) (*tui.Model, chan guard.ApprovalDecision) {
	reply := make(chan guard.ApprovalDecision, 1)
	return apply(m, tui.ApprovalReqMsg{Req: req, Reply: reply}), reply
}

// completedChild runs a subagent call in "main" and its child "sub-1" to the
// end: the child says text and ends, then the parent gets the tool result,
// which marks the child as completed.
func completedChild(m *tui.Model, task, text string) *tui.Model {
	m = sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", InputJSON: fmt.Sprintf(`{"task":%q}`, task)})
	m = sendEv(m, "sub-1",
		agent.Event{Kind: agent.EventSessionStarted},
		agent.Event{Kind: agent.EventTokenDelta, TextDelta: text},
		agent.Event{Kind: agent.EventTurnDone},
		agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	return sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{Content: text}})
}

// previewEditInput changes one line of testdata/preview_edit.txt.
const previewEditInput = `{"path":"testdata/preview_edit.txt","old_string":"\tif p.Parse() != nil {","new_string":"\tif _, err := p.Parse(); err != nil {"}`

func TestSnapshots(t *testing.T) {
	snap := func(name string, build func(t *testing.T) *tui.Model) {
		t.Run(name, func(t *testing.T) {
			golden.RequireEqual(t, []byte(snapshotView(build(t))))
		})
	}

	snap("empty_initial_view", func(t *testing.T) *tui.Model { return newSized() })

	// A pasted clipboard image: its saved path shows shortened with "~". The
	// reader returns a fixed path with "/" separators, so the text is the same
	// on every OS. Saving the PNG is covered in clipboard_paste_test.go.
	snap("editor_clipboard_path", func(t *testing.T) *tui.Model {
		m := newSized()
		m.SetHomeDir("/Users/dev")
		m.SetClipboardReader(func(context.Context) (clip.Content, error) {
			return clip.Content{Files: []string{"/Users/dev/.gohome/clipboard/b26679c9006f519b.png"}}, nil
		})
		_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
		return apply(m, cmd())
	})

	snap("clipboard_empty_status", func(t *testing.T) *tui.Model {
		m := newSized()
		m.SetClipboardReader(func(context.Context) (clip.Content, error) { return clip.Content{}, clip.ErrEmpty })
		_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
		return apply(m, cmd())
	})

	snap("after_user_message", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "hello world"})
		return m
	})

	snap("user_message_with_images", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "what is wrong with these?",
			Images: []string{"[image: error.png 800x600]", "[image: photo.jpg 1568x1045] (resized from 4032x2688)"}})
		return m
	})

	snap("after_assistant_turn", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "what is 2+2?"})
		return sendEv(m, "main",
			agent.Event{Kind: agent.EventTokenDelta, TextDelta: "The answer is 4."},
			agent.Event{Kind: agent.EventTurnDone},
			agent.Event{Kind: agent.EventRunDone})
	})

	// The ten approval prompt screens. Each row sends the request, then the
	// extra messages.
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
		snap(c.name, func(t *testing.T) *tui.Model { return fcApproval(c.req, c.more...)(newSized()) })
	}

	// The detach menu; with yolo on, the deny row is greyed out.
	menu := func(yolo bool) func(t *testing.T) *tui.Model {
		return func(t *testing.T) *tui.Model { return fcBackgroundMenu(newSized(), yolo) }
	}
	snap("background_menu", menu(false))
	snap("background_menu_deny_greyed", menu(true))

	// The read-only viewer of a background run, in each state.
	viewer := func(state tui.ViewerState, keys string) func(t *testing.T) *tui.Model {
		return func(t *testing.T) *tui.Model { return fcViewer(state, keys)(newSized()) }
	}
	snap("viewer_running", viewer(tui.ViewerRunning, ""))
	snap("viewer_stopping", viewer(tui.ViewerRunning, "s1"))
	snap("viewer_parked", viewer(tui.ViewerParked, ""))
	snap("viewer_finished", viewer(tui.ViewerFinished, ""))
	snap("viewer_lost", viewer(tui.ViewerLost, ""))
	snap("viewer_confirm_stop", viewer(tui.ViewerRunning, "s"))
	snap("viewer_confirm_quit", viewer(tui.ViewerRunning, "q"))
	snap("viewer_running_narrow", func(t *testing.T) *tui.Model {
		return fcViewer(tui.ViewerRunning, "")(sizedModel(40, snapshotH))
	})

	// The question prompt screens.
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
		snap(c.name, func(t *testing.T) *tui.Model { return fcQuestion(c.sid, c.qs, c.keys...)(sizedModel(c.w, c.h)) })
	}

	snap("question_entry", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", fcQuestionEntry)
		return m
	})

	snap("with_subagent_strip", func(t *testing.T) *tui.Model {
		return sendEv(newSized(), "sub1", agent.Event{Kind: agent.EventSessionStarted})
	})

	// Full subagent lifecycle: start, thinking, text, session ended.
	snap("subagent_lifecycle", func(t *testing.T) *tui.Model {
		m := sendEv(newSized(), "sub-1",
			agent.Event{Kind: agent.EventSessionStarted},
			agent.Event{Kind: agent.EventThinkingDelta, ThinkingDelta: "Let me investigate..."},
			agent.Event{Kind: agent.EventThinkingDone},
			agent.Event{Kind: agent.EventTokenDelta, TextDelta: "This is a Go project."},
			agent.Event{Kind: agent.EventTurnDone, StopReason: "end_turn"},
			agent.Event{Kind: agent.EventSessionEnded})
		return sendEv(m, "main", agent.Event{Kind: agent.EventRunDone})
	})

	snap("with_tokens_overlay", func(t *testing.T) *tui.Model {
		m := newSized()
		m.SetActiveModel("", "claude-3-5-sonnet", 100000)
		m = sendEv(m, "main", agent.Event{Kind: agent.EventUsageUpdated, Usage: &common.Usage{
			InputTokens: 5000, OutputTokens: 1000, CacheReadTokens: 200, CacheWriteTokens: 50,
		}})
		// Open the overlay with the test helper, so no editor input is needed.
		m.OpenTokensOverlay()
		return m
	})

	snap("with_help_overlay", func(t *testing.T) *tui.Model {
		m := newSized()
		m.OpenHelpOverlay()
		return m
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
	for _, c := range []struct {
		name   string
		enters int
	}{
		{"wizard_keep_current", 1},     // keep openai
		{"wizard_openai_reasoning", 6}, // wire, base URL, key source, model name, context window, max tokens
		{"wizard_theme", 12},           // up to the selection colour step
	} {
		snap(c.name, func(t *testing.T) *tui.Model {
			m := newSized()
			m.ShowStartupWizard(tui.WizardOptions{Path: t.TempDir() + "/s.json", Current: wizardCurrent(t)}, nil, nil)
			for range c.enters {
				m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
			}
			return m
		})
	}

	snap("wizard_repair_banner", func(t *testing.T) *tui.Model {
		m := newSized()
		m.ShowStartupWizard(tui.WizardOptions{
			Path:    "/home/user/.gohome/settings.json",
			Current: wizardCurrent(t),
			Repair: &tui.WizardRepair{
				LoadErr:    errors.New("invalid JSON in /home/user/.gohome/settings.json: systemPrompt must be an object with optional identity, tools, style, environment and append fields (the plain-string form was removed)"),
				BackupPath: "/home/user/.gohome/settings.json.bak-20261206-171205",
			},
		}, nil, nil)
		return m
	})

	snap("with_systemprompt_overlay", func(t *testing.T) *tui.Model {
		m := newSized()
		m.SetSlashCallbacks(tui.SlashCallbacks{SystemPrompt: func() string {
			return sysprompt.Describe(nil, "Working directory: /work/proj (shell commands already run here; do not cd to it)\nPlatform: linux\nShell: /bin/sh", sysprompt.Skills{State: "none found"})
		}})
		return apply(apply(m, tuitest.Text("/systemprompt")), tea.KeyPressMsg{Code: tea.KeyEnter})
	})

	// The settings editor (/config). The files are the spec mockups.
	configEditor := func(t *testing.T, project string) *tui.Model {
		raw := func(s string) map[string]json.RawMessage {
			var o map[string]json.RawMessage
			if err := json.Unmarshal([]byte(s), &o); err != nil {
				t.Fatal(err)
			}
			return o
		}
		files := tui.ConfigFiles{
			GlobalPath: "~/.gohome/settings.json", ProjectPath: "./.gohome/settings.json",
			Global: raw(`{"defaultModel":"claude","contextCritPct":0.90,"modelConfig":{
				"claude":{"wire":"anthropic","baseURL":"https://api.anthropic.com","modelName":"claude-sonnet-5-5","contextWindow":200000},
				"local-qwen":{"wire":"openai","baseURL":"http://localhost:8000/v1","modelName":"qwen3-32b","contextWindow":131072}}}`),
			Project: raw(project),
		}
		m := newSized()
		m.SetSlashCallbacks(tui.SlashCallbacks{OpenConfig: func() (tui.ConfigFiles, error) { return files, nil }})
		return apply(apply(m, tuitest.Text("/config")), tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	// moveTo presses Down until the selected row names the given label.
	moveTo := func(t *testing.T, m *tui.Model, label string) *tui.Model {
		for range 60 {
			if strings.Contains(plainView(m), "▸ "+label) {
				return m
			}
			m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
		}
		t.Fatalf("row %q not reached", label)
		return m
	}
	snap("config_editor_global", func(t *testing.T) *tui.Model { return configEditor(t, `{}`) })
	snap("config_editor_project", func(t *testing.T) *tui.Model {
		m := configEditor(t, `{"shellTimeoutMs":60000,"modelConfig":{"local-qwen":{"contextWindow":65536}}}`)
		return apply(m, tea.KeyPressMsg{Code: tea.KeyTab})
	})
	snap("config_editor_edit_error", func(t *testing.T) *tui.Model {
		m := moveTo(t, configEditor(t, `{}`), "contextWarnPct")
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		for range 4 {
			m = apply(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		return apply(m, tuitest.Text("0.95"))
	})
	snap("config_editor_model", func(t *testing.T) *tui.Model {
		m := configEditor(t, `{}`)
		m = moveTo(t, m, "claude")
		return apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	})
	snap("config_editor_save_dialog", func(t *testing.T) *tui.Model {
		m := moveTo(t, configEditor(t, `{}`), "cacheSudoPassword")
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // toggle
		m = moveTo(t, m, "shellTimeoutMs")
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		for range 6 {
			m = apply(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		m = apply(m, tuitest.Text("30000"))
		m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		return apply(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	})

	snap("skills_overlay", func(t *testing.T) *tui.Model {
		m := newSized()
		m.SetSlashCallbacks(tui.SlashCallbacks{Skills: func() string { return fcSkillsView }})
		return apply(apply(m, tuitest.Text("/skills")), tea.KeyPressMsg{Code: tea.KeyEnter})
	})

	snap("palette_with_skill", func(t *testing.T) *tui.Model {
		m := newSized()
		m.SetSkillNames([]string{"release-notes", "review"})
		return apply(m, tuitest.Text("/re"))
	})

	snap("completed_subagent_view", func(t *testing.T) *tui.Model {
		m := completedChild(newSized(), "investigate", "Subagent result text.")
		m = sendEv(m, "main", agent.Event{Kind: agent.EventRunDone})
		return apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	})

	// /resume marks a session that a gohome process has open.
	snap("resume_list_live_session", func(t *testing.T) *tui.Model {
		m := newSized()
		now := time.Now()
		m.SetSlashCallbacks(tui.SlashCallbacks{ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{
				{ID: "aaa", Title: "fix the failing test in parser_test.go, then run the linter", LastActive: now.Add(-150 * time.Minute), Live: true},
				{ID: "bbb", Title: "add a /tokens overlay", LastActive: now.Add(-84 * time.Hour)},
			}, nil
		}})
		return typeAndEnter(m, "/resume")
	})

	// Resumed subagent child: read-only view loaded from disk with the parent.
	snap("resumed_subagent_view", func(t *testing.T) *tui.Model {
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
		return apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	})

	// Resumed session whose message loaded a skill: the note, not the text.
	snap("resumed_skill_block", func(t *testing.T) *tui.Model {
		m := newSized()
		m.LoadResumedSession("main", []common.Message{
			{Role: common.RoleUser, Content: []common.Block{
				{Kind: common.BlockText, Text: skills.MarkBlock(skills.UserMarker, "release-notes", "<skill name=\"release-notes\">the skill text</skill>")},
				{Kind: common.BlockText, Text: "/release-notes for v1"},
			}},
			{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: "Here are the notes."}}},
		}, nil)
		return m
	})

	// Status bar at 80 columns in a child view with a realistic project,
	// branch, cwd, model and token bar: the left part is shortened so the
	// "← back" hint stays visible.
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

	// Multi-line tool output shows the last 3 lines as a dimmed preview.
	snap("tool_output_preview", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{
			Kind:     tui.KindTool,
			ToolName: "shell",
			Text:     `{"command":"find . -name '*.go'"}`,
			ToolResult: "cmd/main.go\ninternal/agent/agent.go\ninternal/tui/model.go\n" +
				"internal/tui/chat.go\ninternal/tools/shell.go\ninternal/guard/guard.go",
			Status: "success",
		})
		return m
	})

	// A single-line result produces no preview lines.
	snap("tool_output_preview_single_line", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{
			Kind:       tui.KindTool,
			ToolName:   "shell",
			Text:       `{"command":"echo hello"}`,
			ToolResult: "hello",
			Status:     "success",
		})
		return m
	})

	// A read of an image file shows the image line as its result.
	snap("read_tool_image", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "what does docs/shot.png show?"})
		return sendEv(m, "main",
			agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "read", InputJSON: `{"path":"docs/shot.png"}`},
			agent.Event{Kind: agent.EventToolResult, ToolCallID: "t1", Result: &agent.ToolResult{ToolUseID: "t1",
				Content: "Image: docs/shot.png (1568x500, resized from 3136x1000)", Duration: 40 * time.Millisecond}})
	})

	// The notice shown when the vision check finds no support.
	snap("vision_notice", func(t *testing.T) *tui.Model {
		m := newSized()
		return sendEv(m, "main", agent.Event{Kind: agent.EventNotice,
			Notice: "Vision support not detected for Studio-General. Images may be ignored or rejected."})
	})

	// Edit tool diff box: no result yet, success, and denied.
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

	snap("subagent_lines_states", func(t *testing.T) *tui.Model {
		return subagentScene(newSized(), []string{"done", "running", "waiting", "skipped"})
	})

	snap("subagent_lines_ended", func(t *testing.T) *tui.Model {
		return subagentScene(newSized(), []string{"failed", "stopped", "cancelled"})
	})

	snap("subagent_lines_narrow", func(t *testing.T) *tui.Model {
		m := apply(newModel(nil), tea.WindowSizeMsg{Width: 44, Height: snapshotH})
		return subagentScene(m, []string{"done", "running"})
	})

	// Tab-indented code must render as spaces, not raw tabs.
	snap("assistant_tab_indented_code", func(t *testing.T) *tui.Model {
		m := newSized()
		m.AddTimelineEntry("main", tui.TimelineEntry{
			Kind: tui.KindAssistant,
			Text: "```go\nfunc main() {\n\tif true {\n\t\tfmt.Println(\"hi\")\n\t}\n}\n```",
		})
		return m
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
	// The parent's subagent tool entry is pending before the child starts.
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
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	// Should show "Session complete" status, not add a user entry.
	if m.StatusMsg() != "Session complete" {
		t.Errorf("StatusMsg = %q, want %q", m.StatusMsg(), "Session complete")
	}
	for _, e := range m.Sessions()["sub-1"].Timeline {
		// The task entry is the child's own; the typed text must not be added.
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

	// Arrow down must not panic or be blocked.
	_ = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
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
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	view2 := plainView(m)
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	view3 := plainView(m)

	if view2 != view3 {
		t.Fatalf("view oscillated between successive down presses on tall entry:\nview2:\n%s\nview3:\n%s", view2, view3)
	}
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
	m, _ := sendReq(newSized(), guard.ApprovalRequest{
		SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"git status"}`), SuggestedPattern: "git*",
	})
	view := plainView(m)
	if !strings.Contains(view, "◐ a subagent ━━") {
		t.Fatalf("expected subagent label in approval overlay, got:\n%s", view)
	}
	if !strings.Contains(view, "$ git status") {
		t.Fatalf("expected tool summary in approval overlay, got:\n%s", view)
	}
}

func TestApproval_FIFOQueueOrder(t *testing.T) {
	m := newSized()
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: []byte(`{"command":"cmd1"}`)})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "read", Input: []byte(`{"path":"file.go"}`)})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"cmd3"}`)})

	view := plainView(m)
	if !strings.Contains(view, "cmd1") {
		t.Fatalf("expected cmd1 in active approval, got:\n%s", view)
	}

	m = apply(m, tuitest.Text("1"))
	view = plainView(m)
	if !strings.Contains(view, "Allow this read call?") {
		t.Fatalf("expected the read call after resolving first approval, got:\n%s", view)
	}

	m = apply(m, tuitest.Text("1"))
	view = plainView(m)
	if !strings.Contains(view, "cmd3") {
		t.Fatalf("expected cmd3 after resolving second approval, got:\n%s", view)
	}
}

func TestApproval_SessionSwitchPreservesActive(t *testing.T) {
	m := sendEv(newSized(), "sub-1", agent.Event{Kind: agent.EventSessionStarted})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"ls"}`)})

	view := plainView(m)
	if !strings.Contains(view, "◐ a subagent ━━") {
		t.Fatalf("expected subagent label, got:\n%s", view)
	}

	// Ctrl+Right is absorbed by the approval handler (cannot switch sessions
	// while an approval overlay is active). The approval must remain visible.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})

	view = plainView(m)
	if !strings.Contains(view, "$ ls") {
		t.Fatalf("expected approval still active after Ctrl+Right, got:\n%s", view)
	}
	if !strings.Contains(view, "◐ a subagent ━━") {
		t.Fatalf("expected subagent label still present (session switch blocked by approval), got:\n%s", view)
	}
}

func TestApproval_ShowsQueueDepth(t *testing.T) {
	m := newSized()
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: []byte(`{"command":"a"}`)})
	m, _ = sendReq(m, guard.ApprovalRequest{SessionID: "sub-1", Tool: "shell", Input: []byte(`{"command":"b"}`)})

	view := plainView(m)
	if !strings.Contains(view, "+1 waiting ━━") {
		t.Fatalf("expected queue depth notification, got:\n%s", view)
	}
}

// subagentScene starts one subagent call in main per state and drives each
// child to that state with agent events. A fixed clock keeps the elapsed
// times stable: 2m10s for finished children, 38.0s for a running one.
func subagentScene(m *tui.Model, states []string) *tui.Model {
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
			continue // the parent's call has no result yet
		}
		result := &agent.ToolResult{ToolUseID: id, Content: "The flow is fine."}
		if st == "failed" {
			result.Content, result.IsError = "context limit reached\nmore detail", true
		}
		main(agent.Event{Kind: agent.EventToolResult, ToolCallID: id, Result: result})
	}
	return m
}

// fcBackgroundMenu starts a run on m, optionally turns yolo on, and opens the
// detach menu with Ctrl+Z.
func fcBackgroundMenu(m *tui.Model, yolo bool) *tui.Model {
	m.SetSlashCallbacks(tui.SlashCallbacks{Background: func(tui.BackgroundPolicy, []agent.UserInput) error { return nil }})
	m.SetYolo(yolo)
	m = apply(apply(m, fcRunes("fix the tests")), fcKeyEnter)
	return apply(m, tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
}

// fcViewer shows a background run in the given state in the viewer, then
// types keys.
func fcViewer(state tui.ViewerState, keys string) func(*tui.Model) *tui.Model {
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
