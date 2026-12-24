package tui_test

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

const fcChild = "main-sub-1"

func fcSubagentNodes() ([]fcNode, []fcEdge) {
	editIn := `{"path":"parser/parser.go","old_string":"\treturn lex(s)","new_string":"\tif s == \"\" {\n\t\treturn nil\n\t}\n\treturn lex(s)"}`
	editCall := agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "edit", InputJSON: editIn}
	childApproval := fcShellReq
	childApproval.SessionID = fcChild

	nodes := []fcNode{
		// Tools.
		{ID: "x_read", Area: "tools", Label: "read: returns file lines; marks the file as read", Anchor: "internal/tools.(ReadTool).Execute", Covers: []string{"tool:read"}},
		{ID: "x_read_image", Area: "tools", Label: "read on an image file: returns a resized copy as an image (offset and limit ignored); error without a session or when the image is too large", Anchor: "internal/tools.(ReadTool).Execute"},
		{ID: "x_write", Area: "tools", Label: "write: parent dir must exist; refuses a read-only or non-regular file; marks the file as read", Anchor: "internal/tools.(WriteTool).Execute", Covers: []string{"tool:write"}},
		{ID: "x_edit", Area: "tools", Label: "edit: diff preview shown while waiting for approval", Anchor: "internal/tools.(EditTool).Execute", Covers: []string{"tool:edit"},
			Screen: &fcScreen{Marker: "return nil", Height: 30, Build: fcEvents(editCall)}},
		{ID: "x_edit_unread", Area: "tools", Label: "edit on a file not read in this session, or changed on disk since it was read: error", Anchor: "internal/tools.(EditTool).Execute",
			Screen: &fcScreen{Marker: "edit: file must be read first", Height: 30, Build: fcEvents(editCall, agent.Event{Kind: agent.EventToolResult, ToolCallID: "t1",
				Result: &agent.ToolResult{ToolUseID: "t1", Content: "edit: file must be read first", IsError: true, Duration: 2 * time.Millisecond}})}},
		{ID: "x_shell", Area: "tools", Label: "shell: runs with a timeout (default and max from settings)", Anchor: "internal/tools.(ShellTool).Execute", Covers: []string{"tool:shell"}},
		{ID: "x_shell_dir", Area: "tools", Label: "shell: starts in the session's shell folder; the folder it ends in carries over to the next call, with a notice in the result", Anchor: "internal/tools.(ShellTool).updateDir"},
		{ID: "x_shell_dir_reset", Area: "tools", Label: "Ended outside the project and shellAllowCdOutsideProject is off: next call starts in the project folder", Anchor: "internal/tools.(ShellTool).updateDir"},
		{ID: "x_shell_dir_gone", Area: "tools", Label: "Shell folder no longer exists: run in the project folder", Anchor: "internal/tools.startDir"},
		{ID: "x_path", Area: "tools", Label: "A relative path resolves against the current shell folder (the guard's config dir check uses the same)", Anchor: "internal/tools.ResolvePath"},
		{ID: "x_shell_cap", Area: "tools", Label: "shell output keeps the head and tail when too long", Anchor: "internal/tools.newCappedBuffer"},
		{ID: "x_shell_sudo", Area: "tools", Label: "sudo command: password checked first (sudo -v); wrong password clears the cached one", Anchor: "internal/tools.wrapSudoPreauth"},
		{ID: "x_web", Area: "tools", Label: "web_search and web_fetch are registered only when webSearch is configured", Anchor: "cmd/gohome.buildRegistry"},
		{ID: "x_web_search", Area: "tools", Label: "web_search: SearXNG query", Anchor: "internal/tools.(WebSearchTool).Execute", Covers: []string{"tool:web_search"}},
		{ID: "x_web_fetch", Area: "tools", Label: "web_fetch: private addresses blocked; page decoded to UTF-8; text truncated at the byte limit", Anchor: "internal/tools.(WebFetchTool).Execute", Covers: []string{"tool:web_fetch"}},
		{ID: "x_subagent", Area: "tools", Label: "subagent: task required; runs a child agent", Anchor: "internal/tools.(*subagentTool).Execute", Covers: []string{"tool:subagent"}},
		{ID: "x_skill", Area: "tools", Label: "skill: returns the SKILL.md body, the folder path and up to 20 file paths; unknown, disabled or over 100 KiB is an error result", Anchor: "internal/tools.(SkillTool).Execute", Covers: []string{"tool:skill"}},
		{ID: "x_question", Area: "tools", Label: "question: 1 to 4 questions, each with up to 6 options or text only; input that breaks a rule is an error result and shows no prompt; one result line per question", Anchor: "internal/tools.(QuestionTool).Execute", Covers: []string{"tool:question"}},

		// Subagents.
		{ID: "s_spawn", Area: "subagents", Label: "Spawn: a subagent cannot start another subagent", Anchor: "internal/agent.(*Agent).Spawn"},
		{ID: "s_new", Area: "subagents", Label: "New child: next ID, own session file, parent system prompt; a given system_prompt replaces only the identity section", Anchor: "internal/agent.(*Agent).spawnChild"},
		{ID: "s_resume", Area: "subagents", Label: "resume_id given: load that child of this session and continue it", Anchor: "internal/agent.(*Agent).resumeChild"},
		{ID: "s_resume_err", Area: "subagents", Label: "Not a child of this session, or load failed: spawn error", Anchor: "internal/agent.(*Agent).resumeChild"},
		{ID: "s_run", Area: "subagents", Label: "Run the child: same tools except subagent, same guard", Anchor: "internal/agent.(*Agent).runChild",
			Covers: []string{"agent-event:session_started"},
			Screen: &fcScreen{Marker: "◐ subagent  find why TestParseEmpty fails  running", Height: 30, Build: fcChildRunning()}},
		{ID: "s_line", Area: "subagents", Label: "Parent shows each subagent call as one line: state mark, task, tools, elapsed, ctx %, total tokens, tok/s. Narrow screens drop tok/s, then total, then ctx, then cut the task", Anchor: "internal/tui.renderSubagentLine",
			Screen: &fcScreen{Marker: "✓ subagent  Investigate …  done", Height: 30, Build: fcSubagentScene("done", "running", "waiting", "skipped")}},
		{ID: "s_tail", Area: "subagents", Label: "Child running: its two latest tool calls show under the line; gone when it ends", Anchor: "internal/tui.(*Model).subagentInfoFor",
			Screen: &fcScreen{Marker: "└ read parser/parser.go", Height: 30, Build: fcChildRunning()}},
		{ID: "s_waiting", Area: "subagents", Label: "Call not started yet: ○ waiting", Anchor: "internal/tui.(*Model).subagentStateOf",
			Screen: &fcScreen{Marker: "○ subagent  Write tests for the new parser  waiting", Height: 30, Build: fcSubagentScene("done", "running", "waiting", "skipped")}},
		{ID: "s_skipped", Area: "subagents", Label: "Call never started (steered, denied at approval, skipped after an earlier denied call, or cancelled while waiting): – skipped with a reason", Anchor: "internal/tui.skipReason",
			Screen: &fcScreen{Marker: "skipped · steered before it started", Height: 30, Build: fcSubagentScene("done", "running", "waiting", "skipped")}},
		{ID: "s_line_end", Area: "subagents", Label: "Child ended: ✓ done, ✗ failed with a reason, ■ stopped (you denied a call), ■ cancelled", Anchor: "internal/tui.(*Model).subagentStateOf",
			Screen: &fcScreen{Marker: "stopped · 3 tools · 2m10s · you denied a call", Height: 30, Build: fcSubagentScene("failed", "stopped", "cancelled")}},
		{ID: "s_spinner", Area: "subagents", Label: "While a child runs, the main view's spinner shows only Subagent i/n: <task> · <elapsed> (n = subagent calls in that message); the child's own view shows the child's step", Anchor: "internal/tui.(*Model).spinnerText",
			Screen: &fcScreen{Marker: "Subagent 1/1: find why TestParseEmpty… · 12.0s", Height: 30, Build: func(m *tui.Model) *tui.Model {
				m = fcChildRunning()(m)
				return apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSending, SessionID: "main"}})
			}}},
		{ID: "s_approval", Area: "subagents", Label: "Child approval prompts open in whichever view is focused", Anchor: "internal/tui.(*Model).handleApprovalReq",
			Screen: &fcScreen{Marker: "and stop the subagent", Height: 30, Build: func(m *tui.Model) *tui.Model {
				return fcApproval(childApproval)(fcChildRunning()(m))
			}}},
		{ID: "s_view", Area: "subagents", Label: "Enter on a subagent line (or Ctrl+Right / Ctrl+Left) opens the child's own view: session ID, task, its calls, and what it returned. Each view keeps its own cursor and scroll position", Anchor: "internal/tui.(*Model).setFocus",
			Screen: &fcScreen{Marker: "Subagent session main-sub-1", Height: 30, Build: func(m *tui.Model) *tui.Model {
				return fcOpenChild(fcChildRunning()(m))
			}}},
		{ID: "s_view_none", Area: "subagents", Label: "Enter on a subagent line with no child view: status says \"This subagent has not started yet\" while waiting, \"This subagent did not start\" when skipped", Anchor: "internal/tui.(*Model).activateSelectedEntry"},
		{ID: "s_strip", Area: "subagents", Label: "Tabs show at the top once a child view exists or a subagent call in the main view is waiting: main, ◐ running and ○ waiting subagents with what they do on a second line, one tab for the finished ones, and ! for a session with a prompt", Anchor: "internal/tui.(*Model).stripHeight",
			Screen: &fcScreen{Marker: "○ Write tests for the new", Height: 30, Build: fcSubagentScene("waiting")}},
		{ID: "s_back", Area: "subagents", Label: "Left with empty input in a child view: back to the parent view (Esc only cancels)", Anchor: "internal/tui.(*Model).focusParent",
			Screen: &fcScreen{Marker: "enter to open", Height: 30, Build: func(m *tui.Model) *tui.Model {
				return apply(fcOpenChild(fcChildRunning()(m)), tea.KeyPressMsg{Code: tea.KeyLeft})
			}}},
		{ID: "s_steer", Area: "subagents", Label: "Typing in the running child's view steers the child (one message waits, shown as Pending)", Anchor: "internal/tui.(*Frontend).ChildSteerCh",
			Screen: &fcScreen{Marker: "Pending:", Height: 30, Build: fcChildSteer}},
		{ID: "s_steer_late", Area: "subagents", Label: "Child finished before reading the steer: message goes back to the editor", Anchor: "internal/tui.(*Model).takePendingSteer"},
		{ID: "s_end", Area: "subagents", Label: "Child ends: done, cancelled, stopped (user denied), parked or error. A cancel after the child finished still counts as done", Anchor: "internal/agent.(*Agent).childResult",
			Covers: []string{"agent-event:session_ended"}},
		{ID: "s_done", Area: "subagents", Label: "Done: last reply returned to the parent with a resume hint; a reply over 50,000 bytes is cut, with a note to resume for the rest", Anchor: "internal/agent.lastTextIn",
			Screen: &fcScreen{Marker: "Session complete", Height: 30, Build: fcChildDone}},
		{ID: "s_stopped", Area: "subagents", Label: "Stopped or error: result says so, includes the last reply (cut at 50,000 bytes)", Anchor: "internal/agent.lastReplyOrNone"},
		{ID: "s_cancelled", Area: "subagents", Label: "Cancelled before the child finished: the parent run is cancelled too", Anchor: "internal/agent.(*Agent).childResult"},
		{ID: "s_parked", Area: "subagents", Label: "Child parked at a call that waits for approval: ○ parked. The parent parks on its subagent call, with the child's ID", Anchor: "internal/agent.ParkedError",
			Screen: &fcScreen{Marker: "waiting for you", Height: 30, Build: fcSubagentScene("parked")}},
		{ID: "s_park_resume", Area: "subagents", Label: "Parked subagent call resumed: not checked by the guard again; load the child and carry it on from its own parked call. Its view goes back to running", Anchor: "internal/agent.(*Agent).resumeParkedChild"},
		{ID: "s_park_lost", Area: "subagents", Label: "Child file missing or not loadable, or the child is no longer parked: error result that says so, with a resume hint when the child loaded; the parent goes on", Anchor: "internal/agent.(*Agent).resumeParkedChild"},
	}
	edges := []fcEdge{
		{"d_exec", "x_read", "read"},
		{"x_read", "x_read_image", "image file"},
		{"d_exec", "x_write", "write"},
		{"d_exec", "x_edit", "edit"},
		{"d_exec", "x_shell", "shell"},
		{"d_exec", "x_web_search", "web_search"},
		{"d_exec", "x_web_fetch", "web_fetch"},
		{"d_exec", "x_subagent", "subagent"},
		{"d_exec", "x_skill", "skill"},
		{"d_exec", "x_question", "question"},
		{"t_toolcall", "x_edit", "edit preview"},
		{"x_edit", "x_edit_unread", "not read"},
		{"x_shell", "x_shell_cap", ""},
		{"x_shell", "x_shell_dir", ""},
		{"x_shell_dir", "x_shell_dir_reset", "outside the project"},
		{"x_shell", "x_shell_dir_gone", "folder deleted"},
		{"x_read", "x_path", "relative path"},
		{"x_write", "x_path", "relative path"},
		{"x_edit", "x_path", "relative path"},
		{"x_shell", "x_shell_sudo", "sudo"},
		{"x_web", "x_web_search", ""},
		{"x_web", "x_web_fetch", ""},
		{"x_subagent", "s_spawn", ""},

		{"s_spawn", "s_new", "no resume_id"},
		{"s_spawn", "s_resume", "resume_id"},
		{"s_resume", "s_resume_err", "error"},
		{"s_new", "s_run", ""},
		{"s_resume", "s_run", ""},
		{"s_run", "r_start", "child Run"},
		{"s_run", "s_line", ""},
		{"s_line", "s_tail", "running"},
		{"s_line", "s_waiting", "not started"},
		{"s_line", "s_skipped", "never started"},
		{"s_end", "s_line_end", ""},
		{"s_run", "s_approval", ""},
		{"s_run", "s_spinner", ""},
		{"s_run", "s_view", ""},
		{"s_view", "s_steer", "type and Enter"},
		{"s_line", "s_view_none", "Enter, not started"},
		{"x_subagent", "s_strip", ""},
		{"s_view", "s_back", "Left"},
		{"s_run", "s_steer_late", ""},
		{"s_run", "s_end", ""},
		{"s_end", "s_done", "done"},
		{"s_end", "s_stopped", "stopped or error"},
		{"s_end", "s_cancelled", "cancelled"},
		{"s_end", "s_parked", "parked"},
		{"s_parked", "d_park", "parent parks"},
		{"d_each", "s_park_resume", "resumed subagent call"},
		{"s_park_resume", "r_resume", "child ResumeParked"},
		{"s_park_resume", "s_end", ""},
		{"s_park_resume", "s_park_lost", "cannot carry on"},
		{"s_park_lost", "d_result", "tool result"},
		{"s_done", "d_result", "tool result"},
		{"s_stopped", "d_result", "tool result"},
	}
	return nodes, edges
}

// fcChildRunning starts a subagent call in main, starts the child, and gives
// the child one finished and one running tool call.
func fcChildRunning() func(*tui.Model) *tui.Model {
	return func(m *tui.Model) *tui.Model {
		// A fixed clock: the child started 12s before now, so its line is stable.
		now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
		clock := now.Add(-12 * time.Second)
		m.SetNowForTest(func() time.Time { return clock })
		m = fcEvents(agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "subagent",
			InputJSON: `{"task":"find why TestParseEmpty fails"}`})(m)
		child := func(ev agent.Event) {
			ev.SessionID = fcChild
			m = apply(m, tui.AgentEventMsg{SessionID: fcChild, Ev: ev})
		}
		child(agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "t1"})
		clock = now
		child(agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "c1", ToolName: "shell", InputJSON: fcShellIn})
		child(agent.Event{Kind: agent.EventToolResult, ToolCallID: "c1",
			Result: &agent.ToolResult{ToolUseID: "c1", Content: fcShellOut, IsError: true, Duration: 900 * time.Millisecond}})
		child(agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "c2", ToolName: "read", InputJSON: `{"path":"parser/parser.go"}`})
		return m
	}
}

// fcOpenChild moves the cursor from the user message down to the subagent
// line and presses Enter to open the child's view.
func fcOpenChild(m *tui.Model) *tui.Model {
	return apply(apply(m, fcKeyDown), fcKeyEnter)
}

// fcChildSteer types a message in the running child's view. It needs a real
// Frontend for the child steer channel, so it builds its own model.
func fcChildSteer(_ *tui.Model) *tui.Model {
	m := apply(newModel(tui.NewFrontend()), tea.WindowSizeMsg{Width: 80, Height: 30})
	m = apply(fcChildRunning()(m), tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	return apply(apply(m, fcRunes("check lex.go too")), fcKeyEnter)
}

// fcChildDone ends the child and returns its result to the parent, then
// tries to type in the finished child's view.
func fcChildDone(m *tui.Model) *tui.Model {
	m = fcChildRunning()(m)
	child := func(ev agent.Event) {
		ev.SessionID = fcChild
		m = apply(m, tui.AgentEventMsg{SessionID: fcChild, Ev: ev})
	}
	child(agent.Event{Kind: agent.EventToolResult, ToolCallID: "c2",
		Result: &agent.ToolResult{ToolUseID: "c2", Content: "41 func Parse(s string) []Token {", Duration: 3 * time.Millisecond}})
	child(agent.Event{Kind: agent.EventTokenDelta, TextDelta: "Parse returns an EOF token for empty input."})
	child(agent.Event{Kind: agent.EventRunDone})
	child(agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	m = apply(m, tui.AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventToolResult, SessionID: "main", ToolCallID: "t1",
		Result: &agent.ToolResult{ToolUseID: "t1", Content: "Parse returns an EOF token for empty input.", Duration: 8 * time.Second}}})
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	return apply(apply(m, fcRunes("more")), fcKeyEnter)
}

// fcSubagentScene shows one subagent line per state in main.
func fcSubagentScene(states ...string) func(*tui.Model) *tui.Model {
	return func(m *tui.Model) *tui.Model { return subagentScene(m, states) }
}
