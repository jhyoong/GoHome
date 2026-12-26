package tui_test

import (
	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var (
	fcShellReq = guard.ApprovalRequest{
		SessionID: "main", Tool: "shell", Input: []byte(`{"command":"go test ./..."}`),
		Summary: "go test ./...", SuggestedPattern: "go test*",
	}
	fcSudoReq = guard.ApprovalRequest{
		SessionID: "main", Tool: "shell", Input: []byte(`{"command":"sudo apt update"}`),
		Summary: "sudo apt update", SuggestedPattern: "sudo apt update", NeedsSudoPassword: true,
	}
	fcConfigReq = guard.ApprovalRequest{
		SessionID: "main", Tool: "write", Input: []byte(`{"path":"/home/u/.gohome/settings.json","content":"{}"}`),
		Summary: "/home/u/.gohome/settings.json", ConfigWrite: true,
	}
)

func fcGuardNodes() ([]fcNode, []fcEdge) {
	autoReq := fcShellReq
	autoReq.Summary, autoReq.Input = "rm -rf build/", []byte(`{"command":"rm -rf build/"}`)
	autoReq.SuggestedPattern = ""
	autoReq.AutoReason = "deletes a directory recursively"
	autoErrReq := fcShellReq
	autoErrReq.AutoError = "no answer from local-openai (Studio-General) within 30s; raise autoMode.timeoutMs"
	pwOnly := fcSudoReq
	pwOnly.PasswordOnly = true
	dirReq := fcShellReq
	dirReq.Dir = "/home/u/proj/gohome"
	second := fcShellReq
	second.SessionID, second.Summary, second.Input = "sub-1", "ls -la", []byte(`{"command":"ls -la"}`)

	nodes := []fcNode{
		{ID: "g_check", Area: "guard", Label: "Guard.Check: tool call arrives", Anchor: "internal/guard.(*Guard).Check"},
		{ID: "g_denylist", Area: "guard", Label: "Denylist matches?", Anchor: "internal/guard.(*Denylist).Denies"},
		{ID: "g_denylisted", Area: "guard", Label: "Refused: denylisted (no prompt, run continues)", Anchor: "internal/guard.(*Guard).check", Covers: []string{"reason:denylisted"}},
		{ID: "g_config", Area: "guard", Label: "Write to a gohome config dir or a skill folder? (always prompts, any mode)", Anchor: "internal/guard.isConfigWrite",
			Screen: &fcScreen{Marker: "not for this file", Build: fcApproval(fcConfigReq)}},
		{ID: "g_skill", Area: "guard", Label: "skill tool? allow in every mode (reads only skills found at startup)", Anchor: "internal/guard.(*Guard).check", Covers: []string{"reason:skill"}},
		{ID: "g_question", Area: "guard", Label: "question tool? allow in every mode (it only asks the user)", Anchor: "internal/guard.(*Guard).check", Covers: []string{"reason:question"}},
		{ID: "g_yolo", Area: "guard", Label: "Yolo mode on? allow", Anchor: "internal/guard.(*Guard).check", Covers: []string{"reason:yolo"}},
		{ID: "g_whitelist", Area: "guard", Label: "Whitelist allows (shell rule, tool name or web_fetch host)? allow", Anchor: "internal/guard.(*Whitelist).Allows", Covers: []string{"reason:whitelisted"}},
		{ID: "g_auto", Area: "guard", Label: "Auto mode on?", Anchor: "internal/guard.(*Guard).Auto"},
		{ID: "g_auto_skip", Area: "guard", Label: "Tool on the skip list (read-only tools and subagent): allow as auto_safe without asking the classifier", Anchor: "internal/guard.autoSkipTools"},
		{ID: "g_classify", Area: "guard", Label: "Classifier verdict (request retried at most autoMode.maxClassifierRetries times, HTTP and early stream failures together, limited by autoMode.maxTokens and autoMode.timeoutMs; verdict matched case-insensitively). It sees path, command, url and query in full; of other long fields the start and the end, with a mark", Anchor: "internal/guard.(*Guard).classify"},
		{ID: "g_auto_recheck", Area: "guard", Label: "Auto mode still on after the classifier? If /auto turned it off, ignore the verdict and use the normal prompt; if /yolo turned it off, allow", Anchor: "internal/guard.(*Guard).check"},
		{ID: "g_auto_safe", Area: "guard", Label: "Safe: allow", Anchor: "internal/guard.(*Guard).check", Covers: []string{"reason:auto_safe"}},
		{ID: "g_auto_flagged", Area: "guard", Label: "Dangerous: prompt shows \"Classifier: <reason>\" below the command, with no suggested pattern", Anchor: "internal/guard.(*Guard).check",
			Screen: &fcScreen{Marker: "deletes a directory recursively", Build: fcApproval(autoReq)}},
		{ID: "g_auto_failed", Area: "guard", Label: "No classifier, or classifier failed (errors name the model as <config> (<server model>); a timeout names autoMode.timeoutMs, other errors the time): prompt shows \"Classifier failed: <why>\"", Anchor: "internal/autoclass.(*Classifier).Classify",
			Screen: &fcScreen{Marker: "Classifier failed:", Build: fcApproval(autoErrReq)}},
		{ID: "g_classify_cancel", Area: "guard", Label: "Cancelled during classifier: guard error", Anchor: "internal/guard.(*Guard).classify"},
		{ID: "g_sudo", Area: "guard", Label: "Allowed sudo command: ask for the password only", Anchor: "internal/guard.(*Guard).askSudoPassword"},
		{ID: "g_sudo_result", Area: "guard", Label: "Password given: allow; else deny, deny with message, deny and continue, or refuse", Anchor: "internal/guard.(*Guard).askSudoPassword"},
		{ID: "g_suggest", Area: "guard", Label: "Suggest a whitelist pattern with its warning (shell; none when no rule can allow the command) or host in its ASCII form (web_fetch; none when the host cannot be converted)", Anchor: "internal/guard.Suggest"},
		{ID: "g_prompt", Area: "guard", Label: "Ask the frontend (RequestApproval)", Anchor: "internal/guard.(*Guard).promptFrontend"},
		{ID: "g_once", Area: "guard", Label: "Allow once", Anchor: "internal/guard.(*Guard).promptFrontend", Covers: []string{"reason:user_once"}},
		{ID: "g_always", Area: "guard", Label: "Allow always: save pattern or host to the project whitelist (every URL only when the user chose it)", Anchor: "internal/guard.(*Whitelist).AddProject", Covers: []string{"reason:user_always"}},
		{ID: "g_always_once", Area: "guard", Label: "Config write, or saving failed: treated as allow once; after a failed save a notice names the file and the cause (for a subagent also in the main session)", Anchor: "internal/guard.(*Guard).promptFrontend"},
		{ID: "g_denied", Area: "guard", Label: "Deny: the run stops", Anchor: "internal/guard.(*Guard).promptFrontend", Covers: []string{"reason:user_denied"}},
		{ID: "g_denied_steer", Area: "guard", Label: "Deny with message: the tool result says that the user denied the call, then the message", Anchor: "internal/guard.(*Guard).promptFrontend", Covers: []string{"reason:user_denied_steer"}},
		{ID: "g_denied_continue", Area: "guard", Label: "Deny and continue: model told to try another way", Anchor: "internal/guard.DenyContinueMsg", Covers: []string{"reason:user_denied_continue"}},
		{ID: "g_refuse", Area: "guard", Label: "Refuse (headless or background policy): refusal text is the tool result", Anchor: "internal/guard.refusedDecision", Covers: []string{"outcome:refuse", "reason:policy_refused"}},
		{ID: "g_unknown", Area: "guard", Label: "Unknown outcome: not allowed", Anchor: "internal/guard.(*Guard).promptFrontend", Covers: []string{"reason:unknown_outcome"}},

		{ID: "a_req", Area: "tui_approval", Label: "Approval request reaches the TUI", Anchor: "internal/tui.(*Model).handleApprovalReq"},
		{ID: "a_cache", Area: "tui_approval", Label: "Password-only and a cached sudo password? answer at once", Anchor: "internal/tui.(*Model).replyFromCache",
			Screen: &fcScreen{Marker: "Using cached sudo password", Build: fcCachedSudo(pwOnly)}},
		{ID: "a_queued", Area: "tui_approval", Label: "Another prompt open? queue it (one FIFO queue for approvals and questions)", Anchor: "internal/tui.(*Model).showPrompt",
			Screen: &fcScreen{Marker: "+1 waiting", Build: fcApproval(fcShellReq, second)}},
		{ID: "a_show", Area: "tui_approval", Label: "Prompt shown: the main argument, then every other key of the input by name, keys that the tool knows first. Each real line of a command has a mark in front ($, then >), and a wrapped row has none. An edit or write shows its texts as a diff or as content. Control characters, invisible characters and spaces that are not ASCII show as codes, with a warning. In a low window the other keys become a count such as +2 args", Anchor: "internal/tui.renderApprovalOverlay",
			Screen: &fcScreen{Marker: "Esc deny and stop", Build: fcApproval(fcShellReq)}},
		{ID: "a_held", Area: "tui_approval", Label: "Ctrl+Z menu open? hold the approval or question back (FIFO); the line above the chat says how many calls wait. A policy leaves them unanswered for the background policy; back, or a failed detach, shows the first one; Ctrl+C or the end of the run denies them", Anchor: "internal/tui.(*Model).closeBackgroundMenu",
			Screen: &fcScreen{Marker: "1 tool call(s) waiting for you", Build: func(m *tui.Model) *tui.Model { return fcApproval(fcShellReq)(fcBackgroundMenu(m, false)) }}},
		{ID: "a_guarded", Area: "tui_approval", Label: "First prompt of a parked run (--resume, --session, /resume, take-over), a prompt within one second after the Ctrl+Z menu closed, Ctrl+Z pressed at a prompt, or a key or paste less than one second before the prompt opened: drop all input but Ctrl+C for one second, because a key for the screen before it can still arrive. The status line says that a key was ignored", Anchor: "internal/tui.(*Model).openPrompt"},
		{ID: "a_park_again", Area: "tui_approval", Label: "Ctrl+C at the prompt of the call a resumed session waited at (approval or question): not now. The call stays parked without an answer, and gohome quits", Anchor: "internal/tui.(*Model).parkAgain"},
		{ID: "a_menu", Area: "tui_approval", Label: "Menu: arrows and Enter, or keys 1-5. Left and Right switch between Allow and Deny when they are side by side", Anchor: "internal/tui.(*Model).handleApprovalKey"},
		{ID: "a_view", Area: "tui_approval", Label: "v: show the full call, with every key and value; PgUp/PgDown scroll it, or a rule that is too long for its option", Anchor: "internal/tui.(*Model).scrollApprovalSummary",
			Screen: &fcScreen{Marker: "Read every file in docs/", Build: fcApproval(subagentArgsReq, fcRunes("v"))}},
		{ID: "a_edit", Area: "tui_approval", Label: "e: edit the allow-always pattern (shell, not sudo) or host (web_fetch; an empty field means every URL); an invalid one keeps editing", Anchor: "internal/tui.(*Model).handleApprovalKey",
			Screen: &fcScreen{Marker: "Enter keep rule · Esc cancel", Build: fcApproval(fcShellReq, fcRunes("e"))}},
		{ID: "a_allow_once", Area: "tui_approval", Label: "1: Allow once", Anchor: "internal/tui.(*Model).allowApproval", Covers: []string{"outcome:allow_once"}},
		{ID: "a_allow_always", Area: "tui_approval", Label: "2: Allow always", Anchor: "internal/tui.(*Model).allowApproval", Covers: []string{"outcome:allow_always"}},
		{ID: "a_always_blocked", Area: "tui_approval", Label: "Allow always not possible (config write, sudo without pattern, bad pattern, web_fetch without a host): error, prompt stays", Anchor: "internal/tui.(*Model).allowApproval",
			Screen: &fcScreen{Marker: "Allow always is", Build: fcApproval(fcConfigReq, fcRunes("2"))}},
		{ID: "a_deny", Area: "tui_approval", Label: "3 or Esc: Deny", Anchor: "internal/tui.(*Model).handleApprovalKey", Covers: []string{"outcome:deny"}},
		{ID: "a_steer", Area: "tui_approval", Label: "4: Deny and type a message for the model", Anchor: "internal/tui.(*Model).handleApprovalKey", Covers: []string{"outcome:deny_steer"},
			Screen: &fcScreen{Marker: "use make test instead", Build: fcApproval(fcShellReq, fcRunes("4"), fcRunes("use make test instead"))}},
		{ID: "a_deny_continue", Area: "tui_approval", Label: "5: Deny and continue", Anchor: "internal/tui.(*Model).handleApprovalKey", Covers: []string{"outcome:deny_continue"}},
		{ID: "a_dir", Area: "tui_approval", Label: "Shell folder is not the project folder: prompt shows the folder", Anchor: "internal/tui.newApprovalPrompt",
			Screen: &fcScreen{Marker: "in /home/u/proj/gohome", Build: fcApproval(dirReq)}},
		{ID: "a_needs_sudo", Area: "tui_approval", Label: "Sudo command? cached password used, else password dialog", Anchor: "internal/tui.(*Model).allowApproval"},
		{ID: "a_sudo", Area: "tui_approval", Label: "Password dialog: Enter submits (empty is rejected), Esc goes back or denies if password-only", Anchor: "internal/tui.(*Model).handleSudoPasswordKey",
			Screen: &fcScreen{Marker: "sudo needs your password", Build: fcApproval(pwOnly)}},
		{ID: "a_resolve", Area: "tui_approval", Label: "Reply sent to the guard; on allow the spinner shows Processing, then Running <tool>", Anchor: "internal/tui.(*Model).resolveApproval"},
		{ID: "a_promote", Area: "tui_approval", Label: "Next queued prompt shown (cached sudo ones answered)", Anchor: "internal/tui.(*Model).promotePrompt"},
		{ID: "a_deny_all", Area: "tui_approval", Label: "Run cancelled or ended: deny every open, queued and held approval, and dismiss every question", Anchor: "internal/tui.(*Model).dismissAllPrompts"},

		{ID: "q_show", Area: "tui_approval", Label: "Question prompt shown in place of the editor, in any view and over the help and tokens overlays; one question has no tabs and no review", Anchor: "internal/tui.(*Model).handleQuestionReq",
			Screen: &fcScreen{Marker: "3  Type your own answer", Build: fcQuestion("main", fcQuestions[:1])}},
		{ID: "q_tabs", Area: "tui_approval", Label: "Several questions: Enter goes on, Tab and Shift+Tab move; what a tab holds is its answer", Anchor: "internal/tui.(*questionPrompt).handleTabKey",
			Screen: &fcScreen{Marker: "Database ✓   Auth ✓   Table name  Send", Build: fcQuestion("main", fcQuestions, fcRunes("1"), fcRunes("1"), fcRunes("2"))}},
		{ID: "q_review", Area: "tui_approval", Label: "Send tab: review; a question without an answer is left to the model", Anchor: "internal/tui.(*questionPrompt).renderReview",
			Screen: &fcScreen{Marker: "no answer: the model decides", Build: fcQuestion("main", fcQuestions, fcRunes("1"), fcRunes("1"), fcRunes("2"), fcKeyEnter, fcKeyEnter)}},
		{ID: "q_answered", Area: "tui_approval", Label: "Answers sent to the waiting tool call; next queued prompt shown", Anchor: "internal/tui.(*Model).resolveQuestion"},
		{ID: "q_stop", Area: "tui_approval", Label: "Esc or Ctrl+C: question dismissed, the run (or only the subagent that asked) stops; a second Ctrl+C quits", Anchor: "internal/tui.(*Model).resolveQuestion"},

		{ID: "b_req", Area: "tui_approval", Label: "Background run, no screen: the background policy decides. An answer given before the detach still counts; an open prompt or a held request without one is decided here", Anchor: "internal/tui.(*Frontend).decideBackground"},
		{ID: "b_sudo", Area: "tui_approval", Label: "Password-only: is the sudo password already known? If so, allow with it under every policy", Anchor: "internal/tui.(*Frontend).decideBackground"},
		{ID: "b_park", Area: "tui_approval", Label: "park: the call waits for the user, config writes and sudo included; queued messages are dropped", Anchor: "internal/tools.ErrParked", Covers: []string{"background-policy:park"}},
		{ID: "b_deny", Area: "tui_approval", Label: "deny: refuse, as in headless mode", Anchor: "internal/headless.Decide", Covers: []string{"background-policy:deny"}},
		{ID: "b_auto", Area: "tui_approval", Label: "auto: refuse what the classifier did not allow, with the reason, as in headless mode", Anchor: "internal/headless.Decide", Covers: []string{"background-policy:auto"}},
		{ID: "b_yolo", Area: "tui_approval", Label: "yolo: allow; config writes and sudo without a known password are refused, as in headless mode", Anchor: "internal/headless.Decide", Covers: []string{"background-policy:yolo"}},
		{ID: "b_question", Area: "tui_approval", Label: "Background run, a question from the model: an answer given before the detach still counts. park: the question waits for the user. Other policies: no answer, the model uses its own judgement", Anchor: "internal/tui.(*Frontend).decideQuestion"},
		{ID: "b_input", Area: "user_input", Label: "Background run, next input: none after a cancel or a park; else a message already being sent, then a steer the run did not read, then the queued ones as one message, then the input loop ends", Anchor: "internal/tui.(*Frontend).nextBackgroundInput"},
	}
	edges := []fcEdge{
		{"g_check", "g_denylist", ""},
		{"g_denylist", "g_denylisted", "yes"},
		{"g_denylist", "g_config", "no"},
		{"g_config", "g_prompt", "yes"},
		{"g_config", "g_skill", "no"},
		{"g_skill", "g_question", "no"},
		{"g_question", "g_yolo", "no"},
		{"g_question", "d_exec", "yes"},
		{"g_yolo", "g_sudo", "sudo"},
		{"g_yolo", "g_whitelist", "off"},
		{"g_whitelist", "g_sudo", "sudo"},
		{"g_whitelist", "g_auto", "no match"},
		{"g_auto", "g_auto_skip", "skip list"},
		{"g_auto", "g_classify", "on"},
		{"g_auto", "g_suggest", "off"},
		{"g_classify", "g_auto_recheck", "verdict"},
		{"g_auto_recheck", "g_auto_safe", "on, safe"},
		{"g_auto_recheck", "g_auto_flagged", "on, dangerous"},
		{"g_auto_recheck", "g_auto_failed", "on, failed"},
		{"g_auto_recheck", "g_suggest", "turned off, yolo not on"},
		{"g_auto_recheck", "g_sudo", "yolo, sudo"},
		{"g_auto_recheck", "d_exec", "yolo"},
		{"g_classify", "g_classify_cancel", "cancelled"},
		{"g_auto_safe", "g_sudo", "sudo"},
		{"g_auto_flagged", "g_prompt", ""},
		{"g_auto_failed", "g_suggest", ""},
		{"g_suggest", "g_prompt", ""},
		{"g_sudo", "a_req", "password only"},
		{"g_sudo", "g_sudo_result", ""},
		{"g_prompt", "a_req", ""},
		{"a_req", "a_dir", "shell folder moved"},
		{"g_prompt", "g_once", "allow_once"},
		{"g_prompt", "g_always", "allow_always"},
		{"g_always", "g_always_once", "config write or save failed"},
		{"g_prompt", "g_denied", "deny"},
		{"g_prompt", "g_denied_steer", "deny_steer"},
		{"g_prompt", "g_denied_continue", "deny_continue"},
		{"g_prompt", "g_refuse", "refuse"},
		{"g_prompt", "g_unknown", "other"},

		{"a_req", "a_cache", ""},
		{"a_cache", "a_resolve", "cached"},
		{"a_cache", "a_queued", "busy"},
		{"x_question", "q_show", "TUI"},
		{"x_question", "a_queued", "busy"},
		{"q_show", "q_answered", "one question"},
		{"q_show", "q_tabs", "several"},
		{"q_tabs", "q_review", "last one done"},
		{"q_review", "q_answered", "Enter"},
		{"q_answered", "d_result", "answers"},
		{"q_answered", "a_promote", ""},
		{"q_show", "q_stop", "Esc"},
		{"q_show", "a_guarded", "an early key is possible"},
		{"x_question", "a_held", "Ctrl+Z menu open"},
		{"a_held", "q_show", "back, or detach failed"},
		{"a_held", "b_question", "policy picked"},
		{"x_question", "b_question", "background"},
		{"q_show", "b_question", "detached while open"},
		{"b_question", "d_park", "park"},
		{"b_question", "d_result", "other policies"},
		{"q_stop", "d_question_stop", ""},
		{"a_cache", "a_show", "free"},
		{"a_queued", "a_promote", "waits"},
		{"a_show", "a_menu", ""},
		{"a_cache", "a_held", "Ctrl+Z menu open"},
		{"a_held", "a_show", "back, or detach failed"},
		{"a_held", "a_deny_all", "Ctrl+C or run ended"},
		{"a_held", "b_req", "policy picked"},
		{"a_show", "a_guarded", "an early key is possible"},
		{"a_guarded", "a_menu", "one second later"},
		{"a_show", "a_park_again", "Ctrl+C, parked call"},
		{"q_show", "a_park_again", "Ctrl+C, parked call"},
		{"a_park_again", "b_park", "detached"},
		{"a_menu", "a_view", "v"},
		{"a_menu", "a_edit", "e"},
		{"a_menu", "a_allow_once", "1"},
		{"a_menu", "a_allow_always", "2"},
		{"a_menu", "a_deny", "3 / Esc"},
		{"a_menu", "a_steer", "4"},
		{"a_menu", "a_deny_continue", "5"},
		{"a_allow_always", "a_always_blocked", "not possible"},
		{"a_allow_once", "a_needs_sudo", ""},
		{"a_allow_always", "a_needs_sudo", ""},
		{"a_needs_sudo", "a_sudo", "no cached password"},
		{"a_needs_sudo", "a_resolve", "no sudo or cached"},
		{"a_sudo", "a_resolve", "Enter"},
		{"a_deny", "a_resolve", ""},
		{"a_steer", "a_resolve", "Enter"},
		{"a_deny_continue", "a_resolve", ""},
		{"a_resolve", "a_promote", ""},
		{"a_resolve", "g_prompt", "decision"},

		{"g_prompt", "b_req", "background"},
		{"g_sudo", "b_req", "background"},
		{"a_show", "b_req", "detached while open"},
		{"b_req", "b_sudo", "password only"},
		{"b_req", "b_park", "park"},
		{"b_req", "b_deny", "deny"},
		{"b_req", "b_auto", "auto"},
		{"b_req", "b_yolo", "yolo"},
		{"b_sudo", "g_sudo_result", "known"},
		{"b_sudo", "b_park", "not known, park"},
		{"b_sudo", "g_refuse", "not known, other policies"},
		{"b_park", "d_park", "parked"},
		{"b_deny", "g_refuse", ""},
		{"b_auto", "g_refuse", ""},
		{"b_yolo", "g_once", "allow"},
		{"b_yolo", "g_refuse", "config write, or sudo without a password"},
		{"st_loop", "b_input", "background"},
		{"b_input", "r_attach", "message"},
	}
	return nodes, edges
}

func fcApproval(req guard.ApprovalRequest, more ...any) func(*tui.Model) *tui.Model {
	return func(m *tui.Model) *tui.Model {
		m = apply(m, tui.ApprovalReqMsg{Req: req, Reply: make(chan guard.ApprovalDecision, 1)})
		for _, x := range more {
			switch x := x.(type) {
			case guard.ApprovalRequest:
				m = apply(m, tui.ApprovalReqMsg{Req: x, Reply: make(chan guard.ApprovalDecision, 1)})
			case tea.Msg:
				m = apply(m, x)
			}
		}
		return m
	}
}

var fcQuestions = []tools.Question{
	{Label: "Database", Question: "Which database should the cache use?", Options: []tools.QuestionOption{
		{Label: "SQLite", Description: "Single file, no server to run"},
		{Label: "Postgres", Description: "Needs a running server, handles many writers"},
	}},
	{Label: "Auth", Question: "Which login methods should it support?", Multiple: true, Options: []tools.QuestionOption{
		{Label: "Password", Description: "Stored as a bcrypt hash"},
		{Label: "OAuth", Description: "GitHub and Google"},
		{Label: "Magic link", Description: "Needs an email service"},
	}},
	{Label: "Table name", Question: "What should the sessions table be called?"},
}

var fcQuestionEntry = gTool("question", `{"questions":[{"label":"Database","question":"Which database should the cache use?"},{"label":"Auth","question":"Which login methods should it support?"},{"label":"Table name","question":"What should the sessions table be called?"}]}`,
	"Database: SQLite\nAuth: Password, OAuth\nTable name: (no answer: use your own judgement)", "success", 0)

func fcQuestion(sid string, qs []tools.Question, more ...tea.Msg) func(*tui.Model) *tui.Model {
	return func(m *tui.Model) *tui.Model {
		m = apply(m, tui.QuestionReqMsg{Req: tools.QuestionRequest{SessionID: sid, ToolUseID: "t1", Questions: qs}, Reply: make(chan tui.QuestionReply, 1)})
		for _, msg := range more {
			m = apply(m, msg)
		}
		return m
	}
}

func fcCachedSudo(req guard.ApprovalRequest) func(*tui.Model) *tui.Model {
	return func(m *tui.Model) *tui.Model {
		m.SetSettings(config.Settings{CacheSudoPassword: true})
		m = fcApproval(fcSudoReq, fcRunes("1"), fcRunes("hunter2"), fcKeyEnter)(m)
		return fcApproval(req)(m)
	}
}

func fcRunes(s string) tea.KeyPressMsg { return tuitest.Text(s) }

var (
	fcKeyUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	fcKeyDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	fcKeyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
)
