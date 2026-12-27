package tui_test

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/sysprompt"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
)

var fcSettings = config.Settings{
	DefaultModel: "sonnet",
	ModelConfig: map[string]config.ModelConfig{
		"sonnet": {Wire: config.WireAnthropic, BaseURL: "http://192.168.1.20:8080", ModelName: "claude-sonnet-5-5", ContextWindow: 200000},
		"local":  {Wire: config.WireOpenAI, BaseURL: "http://192.168.1.20:8000/v1", ModelName: "qwen3-coder", ContextWindow: 128000},
	},
}

func fcAppNodes() ([]fcNode, []fcEdge) {
	slashScreen := func(cmd string, setup func(*tui.Model)) func(*tui.Model) *tui.Model {
		return func(m *tui.Model) *tui.Model {
			if setup != nil {
				setup(m)
			}
			return apply(apply(m, fcRunes(cmd)), fcKeyEnter)
		}
	}
	listings := func() []session.Listing {
		now := time.Now()
		return []session.Listing{
			{ID: "20261202-140500-a1b2", Title: "fix the failing test in parser_test.go", StartedAt: now.Add(-3 * time.Hour), LastActive: now.Add(-150 * time.Minute)},
			{ID: "20261201-091000-c3d4", Title: "add a /tokens overlay", StartedAt: now.Add(-84 * time.Hour), LastActive: now.Add(-84 * time.Hour)},
		}
	}
	configFiles := func() tui.ConfigFiles {
		data, _ := json.Marshal(fcSettings)
		var global map[string]json.RawMessage
		_ = json.Unmarshal(data, &global)
		return tui.ConfigFiles{GlobalPath: "~/.gohome/settings.json", ProjectPath: "./.gohome/settings.json", Global: global, Project: map[string]json.RawMessage{}}
	}

	nodes := []fcNode{
		{ID: "st_flags", Area: "startup", Label: "Parse flags; --version and --config print and exit; an extra argument or an empty value is a usage error (exit 2); --cwd enters the folder first (a missing folder exits 2, but not for the session commands)", Anchor: "cmd/gohome.main"},
		{ID: "st_modes", Area: "startup", Label: "--auto with --yolo, or --resume with --session: usage error", Anchor: "cmd/gohome.resolveApprove"},
		{ID: "st_approve", Area: "startup", Label: "--approve only with --prompt; pick the headless policy", Anchor: "cmd/gohome.resolveApprove"},
		{ID: "st_settings", Area: "startup", Label: "Load settings: global, then project on top; check each value that is set, and the models in use (the one to start and autoMode.model); an error names the file that set the key", Anchor: "internal/config.DiagnoseStartup"},
		{ID: "st_global_broken", Area: "startup", Label: "Merged load or model checks fail: does the global file fail on its own? No, and the project file is fine or headless: exit with the error", Anchor: "cmd/gohome.startupPlan"},
		{ID: "st_repair", Area: "startup", Label: "Global file broken, interactive: back up settings.json, then run the wizard in repair mode (Esc exits with the error)", Anchor: "internal/config.Backup",
			Screen: &fcScreen{Marker: "Settings could not be loaded", Height: 30, Build: func(m *tui.Model) *tui.Model {
				m.ShowStartupWizard(tui.WizardOptions{Path: "/home/user/.gohome/settings.json", Repair: &tui.WizardRepair{
					LoadErr:    errors.New("invalid JSON in /home/user/.gohome/settings.json: systemPrompt must be an object with optional identity, tools, style, environment and append fields (the plain-string form was removed)"),
					BackupPath: "/home/user/.gohome/settings.json.bak-20261206-171205",
				}}, nil, nil)
				return m
			}}},
		{ID: "st_broken_headless", Area: "startup", Label: "Global file broken, headless: exit with a hint to run gohome in a terminal", Anchor: "cmd/gohome.startupPlan"},
		{ID: "st_project_skip", Area: "startup", Label: "Project file at fault, interactive: start without it (file not changed), notice in the timeline; plan again with the global file only", Anchor: "cmd/gohome.startupPlan"},
		{ID: "st_repair_save", Area: "startup", Label: "Repair save: wizard values, then valid old settings one at a time; dropped ones are listed in a notice", Anchor: "internal/config.CarryOver"},
		{ID: "st_model", Area: "startup", Label: "Pick the model config (--model or defaultModel)", Anchor: "cmd/gohome.(*app).pickModel"},
		{ID: "st_model_missing", Area: "startup", Label: "No model configs and interactive: run the wizard; otherwise exit with an error", Anchor: "cmd/gohome.(*app).pickModel"},
		{ID: "st_validate", Area: "startup", Label: "Check thinking, maxTokensField, wire, baseURL and modelName", Anchor: "internal/config.ResolveModel"},
		{ID: "st_key", Area: "startup", Label: "Resolve the API key and build the client: no apiKey or apiKeyEnv sends no auth header; apiKeyEnv naming an unset or empty variable exits with an error", Anchor: "internal/config.ResolveAPIKey"},
		{ID: "st_guard", Area: "startup", Label: "Load whitelist and denylist, warn about skipped files and entries (a broken global denylist keeps the built-in patterns); register tools", Anchor: "internal/guard.LoadDenylist"},
		{ID: "st_resume", Area: "startup", Label: "--resume: newest session for this directory (a new one if there are none); --session <id or file name>: that session; a session that cannot be found exits with an error", Anchor: "cmd/gohome.(*app).openSession"},
		{ID: "st_lock", Area: "startup", Label: "Take the session lock, then load the file (a load error exits); does another gohome process hold the lock?", Anchor: "cmd/gohome.lockSession"},
		{ID: "st_locked", Area: "startup", Label: "Session open in another gohome process, or running in the background and headless: exit with an error that names the session and the pid (exit 1), and how to watch a background run, with a hint after --resume; the file is not touched", Anchor: "cmd/gohome.inUseError"},
		{ID: "st_background", Area: "startup", Label: "Session running in the background, TUI: watch it first. No lock is taken and no file is written. The setup wizard, --yolo and --auto wait until the take-over", Anchor: "cmd/gohome.runViewer"},
		{ID: "st_new", Area: "startup", Label: "New session, its lock and session file", Anchor: "internal/session.NewSession"},
		{ID: "st_split", Area: "startup", Label: "--control or --prompt set?", Anchor: "cmd/gohome.main"},
		{ID: "st_classifier", Area: "startup", Label: "Set up the auto classifier; apply --yolo and --auto; a setup failure ends the session and exits with an error", Anchor: "cmd/gohome.setupClassifier"},
		{ID: "st_children", Area: "startup", Label: "Resumed: show its history and its subagent sessions", Anchor: "cmd/gohome.loadChildren"},
		{ID: "st_park_run", Area: "startup", Label: "Session parked at a tool call (startup or /resume): start the run that carries on from it, once. After the setup wizard, only when a model works; until then a message and /compact are refused", Anchor: "internal/tui.(*Model).startParkedRun"},
		{ID: "st_wizard", Area: "startup", Label: "Config wizard writes settings; Keep current offers existing values; a save that would not load stays on Confirm", Anchor: "internal/tui.(*Model).ShowStartupWizard",
			Screen: &fcScreen{Marker: "Setup Wizard", Height: 30, Build: func(m *tui.Model) *tui.Model { m.ShowStartupWizard(tui.WizardOptions{}, nil, nil); return m }}},
		{ID: "st_vision", Area: "startup", Label: "Background vision check after each model activation (startup, /model, wizard); one warning notice per model config if no check finds support; never blocks", Anchor: "internal/vision.Detect"},
		{ID: "st_loop", Area: "startup", Label: "Agent goroutine: wait for input, run, apply a queued session swap", Anchor: "cmd/gohome.(*inputLoop).run"},
		{ID: "st_logind", Area: "startup", Label: "Linux, in a login session scope, logind KillUserProcesses=yes (logind.conf and drop-ins): one notice that logout ends gohome even in the background, with the linger hint. Files are only read; none found or readable means no notice. TUI only", Anchor: "cmd/gohome.logindNotice"},
		{ID: "st_exit", Area: "startup", Label: "Quit: close the session file; delete it and its lock file if blank (kept if another process has it open); release the lock last", Anchor: "internal/session.RemoveIfBlank"},
		{ID: "bg_hangup", Area: "startup", Label: "Terminal lost: SIGHUP, or the terminal cannot be read any more (not on Windows). Is a run active?", Anchor: "cmd/gohome.terminalLost"},
		{ID: "bg_hangup_policy", Area: "startup", Label: "Policy for a lost terminal: yolo when yolo mode is on, else park. An open approval prompt is not denied. A lock error is only logged", Anchor: "cmd/gohome.hangUp"},
		{ID: "bg_enter", Area: "startup", Label: "Enter the background: session lock to background with the policy, then the guard mode, then detach the frontend with the queued messages, joined into one. park becomes yolo in yolo mode. The run is not cancelled", Anchor: "cmd/gohome.enterBackground"},
		{ID: "bg_refused", Area: "startup", Label: "Lock not updated, or Windows: a notice says why, and the TUI stays. A held approval prompt is shown", Anchor: "internal/tui.(*Model).pickBackground"},
		{ID: "bg_wait", Area: "startup", Label: "Print the detach message (menu, or Ctrl+C at a parked call), let go of the terminal (stderr goes to the log file), wait until the run and the queued messages are done; session_end says parked or background_done", Anchor: "cmd/gohome.waitInBackground"},
		{ID: "bg_signal", Area: "startup", Label: "SIGINT or SIGTERM: cancel the run and quit, also in the background. SIGHUP and SIGTSTP are dropped in the background", Anchor: "cmd/gohome.watchSignals"},

		{ID: "vw_watch", Area: "startup", Label: "Viewer: show the session read-only, with a panel in place of the editor. An open call or a subagent without an end shows as running. No run starts and a parked call is not asked about", Anchor: "internal/tui.(*Model).StartViewer", Covers: []string{"viewer-state:running"},
			Screen: &fcScreen{Marker: "s stop the run", Build: fcViewer(tui.ViewerRunning, "")}},
		{ID: "vw_poll", Area: "startup", Label: "Viewer poll, 1 s after the last answer: read the lock, then the files. When the files or the lock changed, load all views again and keep the focus, scroll position and expanded entries. While the run goes on, an error is shown in the panel and polling goes on", Anchor: "cmd/gohome.(*runWatch).status"},
		{ID: "vw_parked", Area: "startup", Label: "Run parked: the panel shows the call that waits for approval", Anchor: "internal/tui.(*Model).renderViewer", Covers: []string{"viewer-state:parked"},
			Screen: &fcScreen{Marker: "Waiting for you: shell: rm -rf build/", Build: fcViewer(tui.ViewerParked, "")}},
		{ID: "vw_finished", Area: "startup", Label: "Run finished, failed or cancelled", Anchor: "internal/tui.(*Model).renderViewer", Covers: []string{"viewer-state:finished"},
			Screen: &fcScreen{Marker: "The run finished.", Build: fcViewer(tui.ViewerFinished, "")}},
		{ID: "vw_lost", Area: "startup", Label: "Background process ended without a clean stop: resume from the session file", Anchor: "internal/tui.(*Model).renderViewer", Covers: []string{"viewer-state:lost"},
			Screen: &fcScreen{Marker: "without a clean stop", Build: fcViewer(tui.ViewerLost, "")}},
		{ID: "vw_takeover", Area: "startup", Label: "Session lock free, or held by another process in the foreground: end the viewer to take over, also when the session file cannot be read (opening it then reports the error). An open confirmation is answered first, so that its 1 cannot allow the parked call", Anchor: "internal/tui.(*Model).ViewerTakeOver"},

		{ID: "vw_ended", Area: "startup", Label: "Viewer left (q, SIGINT, SIGTERM, SIGHUP or a lost terminal): print how to watch the run again; exit 0. The run goes on. A viewer that cannot start, for example without a terminal: print the error; exit 1", Anchor: "cmd/gohome.(*runWatch).quitMessage"},

		{ID: "ui_editor", Area: "user_input", Label: "Type or paste in the editor; Shift+Enter or Alt+Enter adds a line. Control and invisible characters become text, so what is sent is what is shown", Anchor: "internal/tui.(*Model).handleNormalKey",
			Screen: &fcScreen{Marker: "fix the failing test", Build: func(m *tui.Model) *tui.Model { return apply(m, fcRunes("fix the failing test")) }}},
		{ID: "ui_at", Area: "user_input", Label: "@query typed or pasted: file search popup, matched along the path in the project; Tab or Enter replaces the query with the path, or does nothing while the row is from an older query and does not match. A recalled prompt or a message put back never opens it, and it closes when its query is gone from the end of the text", Anchor: "internal/tui.(*Model).confirmFileSearch",
			Screen: &fcScreen{Marker: "parser/parser_test.go", Build: func(m *tui.Model) *tui.Model {
				m = apply(m, fcRunes("look at @pars"))
				return apply(m, tui.FileSearchResultMsg{Query: "pars", Results: []tui.ScoredResult{
					{Path: "parser/parser.go", Score: 90}, {Path: "parser/parser_test.go", Score: 80},
				}})
			}}},
		{ID: "ui_clip_key", Area: "user_input", Label: "Ctrl+V or Alt+V, or an empty paste, in the editor: read the clipboard (ignored while a read runs)", Anchor: "internal/tui.(*Model).startClipboardPaste"},
		{ID: "ui_clip_files", Area: "user_input", Label: "Copied files: type their paths", Anchor: "internal/tui.formatPastePaths"},
		{ID: "ui_clip_image", Area: "user_input", Label: "Image: save to ~/.gohome/clipboard/ and type the path; one over 20 MB is refused", Anchor: "internal/clipboard.Save",
			Screen: &fcScreen{Marker: "b26679c9006f519b.png", Build: func(m *tui.Model) *tui.Model {
				m.SetHomeDir("/Users/dev")
				m.SetClipboardReader(func(context.Context) (clip.Content, error) {
					return clip.Content{Files: []string{"/Users/dev/.gohome/clipboard/b26679c9006f519b.png"}}, nil
				})
				_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
				return apply(m, cmd())
			}}},
		{ID: "ui_clip_err", Area: "user_input", Label: "Nothing usable or no clipboard: status message", Anchor: "internal/tui.(*Model).handleClipboardPaste"},
		{ID: "ui_ext", Area: "user_input", Label: "Ctrl+G: write the prompt in an external editor", Anchor: "internal/tui.(*Model).openExternalEditor"},
		{ID: "ui_enter", Area: "user_input", Label: "Enter", Anchor: "internal/tui.(*Model).handleEnter"},
		{ID: "ui_toggle", Area: "user_input", Label: "Empty editor, or view of a finished subagent (the editor is hidden and keeps the draft): expand or collapse the selected tool or thinking entry", Anchor: "internal/tui.(*Model).activateSelectedEntry"},
		{ID: "ui_readonly", Area: "user_input", Label: "View of a subagent that just ended, or replaced session: not sent, the text stays in the editor", Anchor: "internal/tui.(*Model).submitText"},
		{ID: "ui_child", Area: "user_input", Label: "Running subagent view: steer the subagent", Anchor: "internal/tui.(*Model).steerChild"},
		{ID: "ui_busy", Area: "user_input", Label: "Main run active: steer (one waits, shown as Pending until the model reads it), else queue (max 10). A cancelled run that is still stopping: always queue, and the status says why", Anchor: "internal/tui.(*Model).steerOrQueue",
			Screen: &fcScreen{Marker: "Queued:", Build: fcEvents(agent.Event{Kind: agent.EventTokenDelta, TextDelta: "Looking at parser_test.go first."},
				fcRunes("also run go vet"), fcKeyEnter)}},
		{ID: "ui_send", Area: "user_input", Label: "Idle: send to the agent", Anchor: "internal/tui.(*Model).sendInputCmd"},
		{ID: "ui_skill_cmd", Area: "user_input", Label: "/<skill-name> as the first word: the skill text is added before the message (fails: notice, message sent as typed)", Anchor: "internal/agent.(*Agent).addUserMessage"},
		{ID: "ui_ctrlc", Area: "user_input", Label: "Ctrl+C: dismiss the prompt on the screen (at a parked call: leave it parked and quit), else cancel the run, else press again to quit; no offer to quit while a cancelled run is still stopping; twice quickly quits", Anchor: "internal/tui.(*Model).handleCtrlC"},
		{ID: "ui_esc_pullback", Area: "user_input", Label: "Esc while the run is running or stopping, with Pending or Queued messages: put them back in the editor (a pending message the model already took stays); the next Esc starts Esc Esc", Anchor: "internal/tui.(*Model).pullBackUnsent"},
		{ID: "ui_escesc", Area: "user_input", Label: "Esc Esc while running: cancel the run; unread and queued messages go back to the editor in the order they were written", Anchor: "internal/tui.(*Model).cancelRunWith"},
		{ID: "ui_stopping", Area: "user_input", Label: "Cancelled run still stopping: no second Cancelled. line; messages queued since the cancel go back to the editor, else the status says that the run is still stopping", Anchor: "internal/tui.(*Model).returnUnsent",
			Screen: &fcScreen{Marker: "Unsent messages are back in the editor", Build: fcEvents(agent.Event{Kind: agent.EventTokenDelta, TextDelta: "Let me check"},
				fcRunes("/cancel"), fcKeyEnter, fcRunes("also run go vet"), fcKeyEnter, fcRunes("/cancel"), fcKeyEnter)}},
		{ID: "ui_slash", Area: "user_input", Label: "Slash command (Tab completes)", Anchor: "internal/tui.(*Model).handleSlashCommand"},
		{ID: "ui_help", Area: "user_input", Label: "/help: key and command overlay", Anchor: "internal/tui.NewHelpOverlay", Covers: []string{"slash:/help"},
			Screen: &fcScreen{Marker: "Keyboard shortcuts", Height: 40, Build: slashScreen("/help", nil)}},
		{ID: "ui_tokens", Area: "user_input", Label: "/tokens: token usage overlay", Anchor: "internal/tui.NewTokensOverlay", Covers: []string{"slash:/tokens"},
			Screen: &fcScreen{Marker: "Token usage", Build: slashScreen("/tokens", nil)}},
		{ID: "ui_config", Area: "user_input", Label: "/config: settings editor, one file at a time; grey = not set in this file", Anchor: "internal/tui.NewSettingsEditor", Covers: []string{"slash:/config"},
			Screen: &fcScreen{Marker: "qwen3-coder", Height: 40, Build: slashScreen("/config", func(m *tui.Model) {
				m.SetSlashCallbacks(tui.SlashCallbacks{OpenConfig: func() (tui.ConfigFiles, error) { return configFiles(), nil }})
			})}},
		{ID: "ui_config_check", Area: "user_input", Label: "Edit a field: checked as you type; an invalid value cannot be accepted", Anchor: "internal/config.(Field).Parse"},
		{ID: "ui_config_save", Area: "user_input", Label: "Save: both files checked together, and the global file alone; nothing written if they would not load", Anchor: "internal/config.CheckObjects"},
		{ID: "ui_config_stale", Area: "user_input", Label: "A settings file changed on disk since /config read it: nothing written; r reads both files again and drops the unsaved edits, Esc goes back to them", Anchor: "internal/tui.(*SettingsEditor).checkDisk"},
		{ID: "ui_systemprompt", Area: "user_input", Label: "/systemprompt: the system prompt sections, each with its state", Anchor: "internal/tui.NewTextOverlay", Covers: []string{"slash:/systemprompt"},
			Screen: &fcScreen{Marker: "[identity: default]", Height: 40, Build: slashScreen("/systemprompt", func(m *tui.Model) {
				m.SetSlashCallbacks(tui.SlashCallbacks{SystemPrompt: func() string {
					return sysprompt.Describe(nil, "Working directory: /work/proj (shell commands already run here; do not cd to it)\nPlatform: linux\nShell: /bin/sh", sysprompt.Skills{State: "none found"})
				}})
			})}},
		{ID: "ui_skills", Area: "user_input", Label: "/skills: the skills found, their source and state (listed, left out by the size cap, disabled), and scan warnings", Anchor: "internal/tui.NewTextOverlay", Covers: []string{"slash:/skills"},
			Screen: &fcScreen{Marker: "release-notes  project", Height: 40, Build: slashScreen("/skills", func(m *tui.Model) {
				m.SetSlashCallbacks(tui.SlashCallbacks{Skills: func() string { return fcSkillsView }})
			})}},
		{ID: "ui_model", Area: "user_input", Label: "/model: pick a model config (or /model <name>); the active one is first and marked (current)", Anchor: "internal/tui.NewModelSelector", Covers: []string{"slash:/model"},
			Screen: &fcScreen{Marker: "qwen3-coder", Build: slashScreen("/model", func(m *tui.Model) { m.SetSettings(fcSettings) })}},
		{ID: "ui_resume", Area: "user_input", Label: "/resume: session browser (refused while a run is running or stopping); sessions a gohome process has open are marked (open); can delete sessions, but not one another process has open", Anchor: "internal/tui.(*Model).slashResume", Covers: []string{"slash:/resume"},
			Screen: &fcScreen{Marker: "add a /tokens overlay", Build: slashScreen("/resume", func(m *tui.Model) {
				m.SetSlashCallbacks(tui.SlashCallbacks{ListSessions: func() ([]session.Listing, error) { return listings(), nil }})
			})}},
		{ID: "ui_new", Area: "user_input", Label: "/new: start a new session (refused while a run is running or stopping)", Anchor: "internal/tui.(*Model).slashNew", Covers: []string{"slash:/new"}},
		{ID: "ui_yolo", Area: "user_input", Label: "/yolo: toggle yolo mode", Anchor: "internal/tui.(*Model).slashYolo", Covers: []string{"slash:/yolo"},
			Screen: &fcScreen{Marker: "YOLO mode ON", Build: slashScreen("/yolo", nil)}},
		{ID: "ui_auto", Area: "user_input", Label: "/auto or Shift+Tab: toggle auto mode", Anchor: "internal/tui.(*Model).handleSlashCommand", Covers: []string{"slash:/auto"},
			Screen: &fcScreen{Marker: "AUTO mode ON", Build: slashScreen("/auto", nil)}},
		{ID: "ui_mouse", Area: "user_input", Label: "/mouse: toggle mouse capture", Anchor: "internal/tui.(*Model).slashMouse", Covers: []string{"slash:/mouse"}},
		{ID: "ui_background", Area: "user_input", Label: "Ctrl+Z or /background while a run is active: menu to send the session to the background (park, or carry on with deny, auto or yolo). Approval prompts wait until it closes; Ctrl+C cancels the run and closes it. Nothing running: status only", Anchor: "internal/tui.NewBackgroundMenu", Covers: []string{"slash:/background"},
			Screen: &fcScreen{Marker: "Send this session to the background", Build: func(m *tui.Model) *tui.Model { return fcBackgroundMenu(m, false) }}},
		{ID: "ui_cancel", Area: "user_input", Label: "/cancel: cancel the run (or 'Nothing to cancel')", Anchor: "internal/tui.(*Model).handleSlashCommand", Covers: []string{"slash:/cancel"}},
		{ID: "ui_compact", Area: "user_input", Label: "/compact: compact the main session now, whatever its size (refused while a run is running or stopping)", Anchor: "internal/agent.(*Agent).CompactNow", Covers: []string{"slash:/compact"},
			Screen: &fcScreen{Marker: "Compacting · 0.0s", Build: slashScreen("/compact", nil)}},
		{ID: "ui_clear_queue", Area: "user_input", Label: "/clear-queue: drop queued messages", Anchor: "internal/tui.(*Model).handleSlashCommand", Covers: []string{"slash:/clear-queue"}},
		{ID: "ui_quit", Area: "user_input", Label: "/quit: exit", Anchor: "internal/tui.(*Model).handleSlashCommand", Covers: []string{"slash:/quit"}},
		{ID: "ui_unknown", Area: "user_input", Label: "Not a known command (e.g. /frob): sent to the model as a normal message", Anchor: "internal/tui.isSlashCommand",
			Screen: &fcScreen{Marker: "> /frob", Build: slashScreen("/frob", nil)}},
		{ID: "vw_keys", Area: "user_input", Label: "Viewer keys: scrolling, the cursor, subagent views, Enter to expand, Ctrl+H, s and q. All other keys and pastes do nothing", Anchor: "internal/tui.(*Model).handleViewerKey"},
		{ID: "vw_stop", Area: "user_input", Label: "Viewer, s while the run is running: ask, then stop the background run: read the lock again and send SIGINT to its pid, only when it is a live background lock", Anchor: "cmd/gohome.(*runWatch).stop",
			Screen: &fcScreen{Marker: "1  Stop the run", Build: fcViewer(tui.ViewerRunning, "s")}},
		{ID: "vw_stopping", Area: "user_input", Label: "Stop sent: stopping, until a poll says parked, finished or lost. If the stop fails, the panel shows the error and the polled state", Anchor: "internal/tui.(*viewer).state", Covers: []string{"viewer-state:stopping"},
			Screen: &fcScreen{Marker: "━ stopping ━━", Build: fcViewer(tui.ViewerRunning, "s1")}},
		{ID: "vw_quit", Area: "user_input", Label: "Viewer, q or Ctrl+C: ask, then quit without a take-over; the run goes on. A second Ctrl+C quits at once", Anchor: "internal/tui.(*Model).renderViewerConfirm",
			Screen: &fcScreen{Marker: "1  Quit the viewer", Build: fcViewer(tui.ViewerRunning, "q")}},

		{ID: "ss_lock", Area: "session_state", Label: "/resume: take the lock of the chosen session before it is loaded; refused with a message when another process holds it, or when it is the active session", Anchor: "cmd/gohome.resumeSession"},
		{ID: "ss_swap", Area: "session_state", Label: "Swap the session: the lock moves with it, and the old one is released after the old file is closed. Refused with an error while a run is active (the TUI refuses /new and /resume before that)", Anchor: "internal/agent.(*SessionState).Swap"},
		{ID: "ss_swapped", Area: "session_state", Label: "TUI switches to the new session and drops the views of the old one", Anchor: "internal/tui.(*Model).dropOtherSessions",
			Screen: &fcScreen{Marker: "New session: 20261203-101500-e5f6", Build: slashScreen("/new", func(m *tui.Model) {
				m.SetSlashCallbacks(tui.SlashCallbacks{NewSession: func() (string, error) { return "20261203-101500-e5f6", nil }})
			})}},
		{ID: "ss_swap_fail", Area: "session_state", Label: "Swap refused, or the new file did not open: the status line shows the error, and the lock of the new session is released. The session in use stays open and locked", Anchor: "internal/agent.ErrRunActive"},
		{ID: "ss_writer", Area: "session_state", Label: "Messages, approvals and results are written to the session JSONL", Anchor: "internal/session.(*Writer).Emit"},
		{ID: "ss_write_fail", Area: "session_state", Label: "Write failed, or a cancelled message was not cut out because another process changed the file: 'session not saved' notice, once per session. A subagent file that was not saved gives a notice in the main session, and an old file that fails at a swap a notice in the new one", Anchor: "cmd/gohome.(*inputLoop).run"},
		{ID: "ss_list", Area: "session_state", Label: "List sessions for this directory (subagents hidden)", Anchor: "internal/session.List"},
		{ID: "ss_load", Area: "session_state", Label: "Load: replay the JSONL into history; lines it cannot read are skipped and tool results with no call are dropped, both with a log line; a reply with no user message before it gets a placeholder; the last tool result restores the shell folder", Anchor: "internal/session.Load"},
		{ID: "ss_reload", Area: "session_state", Label: "Reload after save: live settings apply, active model client and classifier client rebuilt if changed (a classifier that cannot be built is removed, so calls go to the prompt), restart-only changes listed in a notice", Anchor: "cmd/gohome.reloadSettings"},
		{ID: "ss_model", Area: "session_state", Label: "Model switch: new client and settings for the next turn", Anchor: "cmd/gohome.applyModelConfig"},
	}
	edges := []fcEdge{
		{"st_flags", "st_modes", ""},
		{"st_modes", "st_approve", ""},
		{"st_approve", "st_settings", ""},
		{"st_settings", "st_model", "ok"},
		{"st_settings", "st_global_broken", "fails"},
		{"st_global_broken", "st_repair", "yes, interactive"},
		{"st_global_broken", "st_broken_headless", "yes, headless"},
		{"st_global_broken", "st_project_skip", "no, project at fault, interactive"},
		{"st_project_skip", "st_settings", "global only"},
		{"st_repair", "st_repair_save", "save"},
		{"st_repair_save", "st_loop", ""},
		{"st_model", "st_model_missing", "not found"},
		{"st_model_missing", "st_wizard", "interactive"},
		{"st_model", "st_validate", "found"},
		{"st_validate", "st_key", ""},
		{"st_key", "st_guard", ""},
		{"st_guard", "st_resume", ""},
		{"st_resume", "st_lock", "found"},
		{"st_lock", "ss_load", "free"},
		{"st_lock", "st_locked", "held"},
		{"st_lock", "st_background", "held, background, TUI"},
		{"st_resume", "st_new", "none"},
		{"ss_load", "st_split", ""},
		{"st_new", "st_split", ""},
		{"st_split", "st_classifier", "neither: TUI"},
		{"st_classifier", "st_children", "resumed"},
		{"st_classifier", "st_loop", ""},
		{"st_classifier", "st_vision", "model active"},
		{"st_children", "st_loop", ""},
		{"st_children", "st_park_run", "parked"},
		{"st_wizard", "st_park_run", "saved, parked"},
		{"ss_swapped", "st_park_run", "parked"},
		{"st_park_run", "st_loop", "ResumeParked input"},
		{"st_wizard", "st_loop", "saved"},
		{"st_loop", "r_attach", "input"},
		{"st_loop", "r_cancelled", "input cancelled before it started"},
		{"r_done", "st_loop", ""},
		{"ui_quit", "st_exit", ""},
		{"bg_hangup", "bg_hangup_policy", "yes"},
		{"bg_hangup", "st_exit", "no"},
		{"bg_hangup_policy", "bg_enter", ""},
		{"ui_background", "bg_enter", "policy picked"},
		{"ui_background", "bg_refused", "Windows"},
		{"bg_enter", "bg_refused", "lock error, menu"},
		{"bg_enter", "b_req", "approval needed"},
		{"bg_enter", "bg_wait", ""},
		{"bg_wait", "b_input", "next input"},
		{"bg_wait", "st_exit", "run ended"},
		{"bg_signal", "r_cancelled", "run active"},
		{"bg_signal", "st_exit", ""},

		{"st_background", "vw_watch", "running"},
		{"st_background", "vw_takeover", "ended by now"},
		{"vw_watch", "vw_poll", "each second"},
		{"vw_poll", "vw_parked", "parked"},
		{"vw_poll", "vw_finished", "finished"},
		{"vw_poll", "vw_lost", "lost"},
		{"vw_parked", "vw_takeover", "lock free"},
		{"vw_finished", "vw_takeover", "lock free"},
		{"vw_lost", "vw_takeover", "lock free"},
		{"vw_watch", "vw_keys", "key"},
		{"vw_keys", "vw_stop", "s"},
		{"vw_keys", "vw_quit", "q or Ctrl+C"},
		{"vw_stop", "vw_stopping", "1 or Enter"},
		{"vw_stopping", "vw_poll", ""},
		{"vw_stopping", "bg_signal", "SIGINT"},
		{"vw_quit", "vw_ended", "1 or Enter"},
		{"vw_watch", "vw_ended", "signal"},
		{"vw_takeover", "st_resume", "open the session by its ID"},

		{"ui_editor", "ui_at", "@"},
		{"ui_editor", "ui_ext", "Ctrl+G"},
		{"ui_editor", "ui_clip_key", "Ctrl+V, Alt+V or empty paste"},
		{"ui_clip_key", "ui_clip_files", "files"},
		{"ui_clip_key", "ui_clip_image", "image"},
		{"ui_clip_key", "ui_clip_err", "nothing or error"},
		{"ui_editor", "ui_enter", "Enter"},
		{"ui_editor", "ui_ctrlc", "Ctrl+C"},
		{"ui_editor", "ui_esc_pullback", "Esc, unsent messages"},
		{"ui_esc_pullback", "ui_escesc", "next Esc"},
		{"ui_editor", "ui_escesc", "Esc Esc"},
		{"ui_enter", "ui_toggle", "empty or finished view"},
		{"ui_enter", "ui_slash", "known /command"},
		{"ui_enter", "ui_readonly", "ended view"},
		{"ui_enter", "ui_child", "running subagent view"},
		{"ui_enter", "ui_busy", "main run active"},
		{"ui_enter", "ui_send", "idle"},
		{"ui_send", "st_loop", ""},
		{"ui_send", "ui_skill_cmd", "first word /<skill-name>"},
		{"ui_busy", "ui_skill_cmd", "first word /<skill-name>"},
		{"ui_busy", "r_steer_q", "steer"},
		{"ui_child", "s_steer", ""},
		{"ui_ctrlc", "a_deny_all", "cancel"},
		{"ui_ctrlc", "r_cancelled", "cancel"},
		{"ui_escesc", "r_cancelled", ""},
		{"ui_ctrlc", "ui_stopping", "cancelled before"},
		{"ui_cancel", "ui_stopping", "cancelled before"},
		{"ui_stopping", "r_done", "run stops"},
		{"ui_slash", "ui_help", ""},
		{"ui_slash", "ui_tokens", ""},
		{"ui_slash", "ui_config", ""},
		{"ui_config", "ui_config_check", ""},
		{"ui_config", "ui_config_save", ""},
		{"ui_config_save", "ui_config_stale", "changed on disk"},
		{"ui_config_stale", "ui_config", "r or Esc"},
		{"ui_config_save", "ss_reload", ""},
		{"ui_slash", "ui_model", ""},
		{"ui_slash", "ui_resume", ""},
		{"ui_slash", "ui_new", ""},
		{"ui_slash", "ui_yolo", ""},
		{"ui_slash", "ui_auto", ""},
		{"ui_slash", "ui_mouse", ""},
		{"ui_slash", "ui_cancel", ""},
		{"ui_slash", "ui_clear_queue", ""},
		{"ui_slash", "ui_compact", ""},
		{"ui_compact", "r_compact", ""},
		{"ui_slash", "ui_skills", ""},
		{"ui_slash", "ui_quit", ""},
		{"ui_enter", "ui_unknown", "unknown /word"},
		{"ui_unknown", "ui_send", ""},
		{"ui_cancel", "r_cancelled", ""},
		{"ui_yolo", "g_yolo", "guard setting"},
		{"ui_auto", "g_auto", "guard setting"},
		{"ui_resume", "ss_list", ""},
		{"ui_resume", "ss_lock", "pick"},
		{"ss_lock", "ss_swap", "free"},
		{"ui_new", "ss_swap", ""},
		{"ui_model", "ss_model", ""},
		{"ss_swap", "ss_load", "resume"},
		{"ss_swap", "ss_swapped", "ok"},
		{"ss_swap", "ss_swap_fail", "error"},
		{"st_loop", "ss_writer", ""},
		{"ss_writer", "ss_write_fail", "error"},
	}
	return nodes, edges
}

const fcSkillsView = "Folders: /work/proj/.agents/skills (project), /home/u/.agents/skills (user)\n\n" +
	"release-notes  project  /work/proj/.agents/skills/release-notes/SKILL.md  listed\n" +
	"review  user  /home/u/.agents/skills/review/SKILL.md  disabled\n\n" +
	"Warnings:\nskill /home/u/.agents/skills/broken/SKILL.md: no description, skipped"
