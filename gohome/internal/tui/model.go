package tui

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

const (
	KindUser      = "user"
	KindAssistant = "assistant"
	KindThinking  = "thinking"
	KindTool      = "tool"
	KindNotice    = "notice"
	KindStats     = "stats"
)

// TurnStatsData holds per-turn performance metrics for display.
type TurnStatsData struct {
	TPS              float64
	OutputTokens     int
	InputTokens      int
	CacheReadTokens  int
	CacheWriteTokens int
	Elapsed          time.Duration
}

// TimelineEntry is a single item in a session's conversation history.
type TimelineEntry struct {
	Kind        string // KindUser | KindAssistant | KindTool | KindNotice | KindStats
	Text        string
	ToolName    string
	ToolUseID   string // LLM-assigned tool_use ID for matching results to calls
	ToolResult  string
	Expanded    bool
	Status      string // "" | "pending" | "success" | "error" (tool entries only)
	DiffPreview string // pre-formatted unified diff for edit tool calls

	Duration  time.Duration  // tool execution wall-clock time
	TurnStats *TurnStatsData // per-turn stats (KindStats entries only)

	ChildSessionID string // links subagent tool entry to child session
	// Subagent is what the line of a subagent entry shows. rebuildViewport
	// fills it for the focused session.
	Subagent *subagentInfo

	// streamTail holds an incomplete escape sequence or UTF-8 character from
	// the end of the last streamed delta, until the next delta completes it.
	streamTail string

	cachedLines      []string
	cachedWidth      int
	cachedExpanded   bool
	cachedText       string
	cachedResult     string
	cachedDiffStatus string
	cachedSubagent   subagentInfo
}

// cacheValid reports whether the cached render output is still usable
// at the given terminal width.
func (e *TimelineEntry) cacheValid(width int) bool {
	return e.cachedLines != nil &&
		e.cachedWidth == width &&
		e.cachedExpanded == e.Expanded &&
		e.cachedText == e.Text &&
		e.cachedResult == e.ToolResult &&
		e.cachedDiffStatus == e.Status &&
		e.cachedSubagent == e.subagentOrZero()
}

// subagentOrZero returns the subagent line info, or the zero value.
func (e *TimelineEntry) subagentOrZero() subagentInfo {
	if e.Subagent == nil {
		return subagentInfo{}
	}
	return *e.Subagent
}

// SessionView holds the display state for one agent session.
type SessionView struct {
	ID        string
	Depth     int
	Title     string
	Timeline  []TimelineEntry
	InFlight  bool
	Completed bool
	Usage     common.Usage
	// TotalTokens sums contextTokens over every usage update (or loaded
	// assistant message), so it counts all requests, not just the last.
	TotalTokens int
	StartedAt   time.Time
	EndedAt     time.Time
	EndReason   string
	// Task is the short task description of a subagent session.
	Task string
	// PendingSteer is a message typed during a run and sent on the steer
	// channel that the agent has not read yet. It moves into the timeline on
	// EventSteerDelivered, or back into the editor if the run ends first.
	PendingSteer string

	// activity is what the session is doing now, shown by the spinner.
	activity activity

	// view and viewCursor are the scroll position and cursor saved when
	// another view was focused; viewSaved is false until then.
	view       chatScroll
	viewCursor int
	viewSaved  bool

	// Context-fullness warning sentinels (Task 11.16).
	warned80 bool
	warned95 bool
}

// statusHeight is the height reserved for the status bar.
const statusHeight = 1

// wheelFlushInterval is how long wheel events are combined before scrolling.
const wheelFlushInterval = 16 * time.Millisecond

// wheelFlushMsg applies the accumulated wheel delta.
type wheelFlushMsg struct{}

// Model is the root Bubble Tea model for gohome.
type Model struct {
	theme         style.Theme
	sessions      map[string]*SessionView
	order         []string
	focused       string
	childToParent map[string]string

	// mainID is the depth-0 session the agent runs. Subagent views are
	// read-only; input, cancel, queue and spinner all follow this session.
	mainID string
	// mainRuns counts the runs sent to the agent that have not sent RunDone
	// yet. A cancelled run still sends a late RunDone, so the count keeps it
	// from ending the next run.
	mainRuns int

	editor  *EditorComponent
	chat    *ChatComponent
	spinner *SpinnerComponent
	inputCh chan string
	steerCh chan string
	// childSteerCh steers the running subagent (ADR-002).
	childSteerCh chan string
	winW         int
	winH         int

	fileSearch    *FileSearchPopup
	fileSearching bool
	activeModal   Interactive

	homeDir string
	cwd     string

	settings config.Settings

	pendingMessages []string
	pending         *PendingMessagesComponent

	// cursor indexes the focused session's Timeline. When input is empty,
	// Up/Down move the cursor; Enter on a tool entry toggles expansion.
	cursor int

	// LLM and context window settings.
	modelName      string  // LLM model name; "?" when empty
	configName     string  // model config key name for status bar
	yolo           bool    // YOLO mode (skip approval)
	auto           bool    // AUTO mode (classifier approves safe calls)
	contextWindow  int     // context window size; defaults to 128000
	contextWarnPct float64 // ratio at which to show 80% warning
	contextCritPct float64 // ratio at which to show 95% critical warning

	// Git context for the status bar.
	gitBranch  string
	projectDir string

	// Config overlay state.
	configGlobalPath  string
	configProjectPath string
	configEditScope   string

	// Approval overlay state.
	// activeApproval is the prompt currently displayed in the input region.
	// approvalQueue holds pending approvals in FIFO order (any session).
	activeApproval *approvalPrompt
	approvalQueue  []*approvalPrompt

	// statusMsg is a transient message shown near the status bar (Task 11.14).
	statusMsg string

	// onYoloChange is called whenever the /yolo command toggles the YOLO flag.
	// It is set via SetYoloCallback and allows the TUI to propagate the change
	// to the guard without importing the guard package directly.
	onYoloChange func(bool)

	// onAutoChange is called whenever the /auto command toggles AUTO mode.
	onAutoChange func(bool)

	// Context warning tracking per session (Task 11.16).
	// warned80/warned95 are set in handleAgentEvent to fire once per session.
	contextNotice string // most recent context warning for the notification line

	// lastCtrlC records the time of the most recent Ctrl+C press.
	// A second press within 500ms quits; a single press cancels the current turn.
	lastCtrlC time.Time

	// lastEsc records the time of the most recent Esc press during a run.
	// A second press within 500ms cancels the run.
	lastEsc time.Time

	sudoPasswordCache string

	mouseEnabled   bool
	mouseActive    bool // true when terminal is in mouse capture mode
	mouseHintUntil time.Time

	// wheelDelta accumulates wheel lines (negative is up) until the next
	// wheelFlushMsg; wheelPending is true while a flush tick is scheduled.
	wheelDelta   int
	wheelPending bool
	termProgram  string // TERM_PROGRAM, for the text selection hint
	goos         string // runtime.GOOS, for the text selection hint

	// slashCB holds optional callbacks wired to slash commands (/new, /resume,
	// /model, /cancel). Set via SetSlashCallbacks.
	slashCB SlashCallbacks

	renderThrottleMs int
	lastRenderTime   time.Time
	renderPending    bool

	// lastView is the most recent View output. While renderPending is set,
	// View returns it instead of re-rendering so throttled deltas cost nothing.
	lastView string

	// spinnerTicking is true while a spinner tick is scheduled. It ensures only
	// one tick chain runs at a time.
	spinnerTicking bool

	// now is the clock for subagent start, end and elapsed times. Tests set
	// a fixed clock so the lines are stable.
	now func() time.Time
}

// renderThrottleMsg fires when a deferred render is due.
type renderThrottleMsg struct{}

// mouseHintExpiredMsg fires when the mouse selection hint should be hidden.
type mouseHintExpiredMsg struct{}

// New creates and returns a new Model with an initial session whose ID matches
// the agent session. fe may be nil (tests that do not need agent routing or
// input submission). When fe is non-nil, the Model shares fe.input so submitted
// text reaches AwaitUserInput.
func New(fe *Frontend, sessionID string) *Model {
	if sessionID == "" {
		sessionID = "main"
	}
	main := &SessionView{
		ID:    sessionID,
		Depth: 0,
		Title: "main",
	}

	var inputCh chan string
	var steerCh, childSteerCh chan string
	if fe != nil {
		inputCh = fe.input
		steerCh = fe.steer
		childSteerCh = fe.childSteer
	} else {
		inputCh = make(chan string, 1)
	}

	m := &Model{
		theme:          style.Default(),
		sessions:       map[string]*SessionView{sessionID: main},
		order:          []string{sessionID},
		focused:        sessionID,
		childToParent:  make(map[string]string),
		mainID:         sessionID,
		inputCh:        inputCh,
		steerCh:        steerCh,
		childSteerCh:   childSteerCh,
		mouseEnabled:   true,
		mouseActive:    true,
		termProgram:    os.Getenv("TERM_PROGRAM"),
		goos:           runtime.GOOS,
		contextWindow:  config.DefaultContextWindow,
		now:            time.Now,
		contextWarnPct: config.DefaultContextWarnPct,
		contextCritPct: config.DefaultContextCritPct,
		editor:         NewEditor(80, 24),
		spinner:        NewSpinner(),
		fileSearch:     NewFileSearchPopup(),
	}
	m.chat = NewChat(&main.Timeline, 20)
	m.pending = NewPendingMessages(&m.pendingMessages)
	return m
}

// SetModelName sets the LLM model name shown in the status bar.
func (m *Model) SetModelName(name string) {
	m.modelName = name
}

// SetConfigName sets the model config key name shown in the status bar.
func (m *Model) SetConfigName(name string) {
	m.configName = name
}

// SetGitBranch sets the git branch displayed in the status bar.
func (m *Model) SetGitBranch(branch string) {
	m.gitBranch = branch
}

// SetProjectDir sets the project directory displayed in the status bar.
func (m *Model) SetProjectDir(dir string) {
	m.projectDir = dir
}

// SetYolo sets YOLO mode. When true the status bar shows a red [YOLO] badge.
// Turning it on turns AUTO mode off.
func (m *Model) SetYolo(yolo bool) {
	m.yolo = yolo
	if yolo {
		m.auto = false
	}
}

// SetYoloCallback registers a function that is called whenever the /yolo
// command toggles YOLO mode. The argument is the new yolo value.
// This keeps the TUI decoupled from the concrete guard type.
func (m *Model) SetYoloCallback(fn func(bool)) {
	m.onYoloChange = fn
}

// SetAuto sets AUTO mode. When true the status bar shows an [AUTO] badge.
// Turning it on turns YOLO mode off.
func (m *Model) SetAuto(auto bool) {
	m.auto = auto
	if auto {
		m.yolo = false
	}
}

// SetAutoCallback registers a function that is called whenever the /auto
// command toggles AUTO mode. The argument is the new auto value.
func (m *Model) SetAutoCallback(fn func(bool)) {
	m.onAutoChange = fn
}

// SetSlashCallbacks registers the callbacks invoked by /new, /resume, /cancel,
// and /model slash commands.
func (m *Model) SetSlashCallbacks(cb SlashCallbacks) {
	m.slashCB = cb
}

func (m *Model) SetHomeDir(dir string)         { m.homeDir = dir }
func (m *Model) SetCWD(dir string)             { m.cwd = dir }
func (m *Model) SetSettings(s config.Settings) { m.settings = s }
func (m *Model) SetRenderThrottleMs(ms int)    { m.renderThrottleMs = ms }

// ShowStartupWizard opens the config wizard as a modal overlay. Called from
// main.go when no model configs exist, or to repair a settings file that
// failed to load. onSave gets the saved path and the settings a repair
// could not keep. onCancel (may be nil) runs after the wizard closes
// without saving.
func (m *Model) ShowStartupWizard(opts WizardOptions, onSave func(path string, dropped []string), onCancel func()) {
	var w *ConfigWizard
	saved := false
	w = NewConfigWizard(opts,
		func() {
			m.activeModal = nil
			if !saved && onCancel != nil {
				onCancel()
			}
		},
		func(path string) {
			// Keep the modal open: the wizard shows the denylist offer next
			// and closes itself through onCancel.
			saved = true
			if onSave != nil {
				onSave(path, w.Dropped())
			}
		},
	)
	m.activeModal = w
}

// ShowNotice appends a notice to the focused session's timeline. It must be
// called from the Bubble Tea update loop (for example a wizard callback).
func (m *Model) ShowNotice(text string) {
	m.addNotice(m.focused, text)
}

// SetContextWindow sets the total context window size used in the token bar.
// If size <= 0 the default is used.
func (m *Model) SetContextWindow(size int) {
	if size <= 0 {
		size = config.DefaultContextWindow
	}
	m.contextWindow = size
}

// SetContextThresholds sets the warn and critical context-fullness ratios.
func (m *Model) SetContextThresholds(warn, crit float64) {
	if warn <= 0 || crit <= 0 || warn >= crit || warn > 1 || crit > 1 {
		m.contextWarnPct = config.DefaultContextWarnPct
		m.contextCritPct = config.DefaultContextCritPct
		return
	}
	m.contextWarnPct = warn
	m.contextCritPct = crit
}

// StatusBarForTest returns the rendered status bar string. Exported for tests.
func (m *Model) StatusBarForTest() string { return m.statusBar() }

// Focused returns the ID of the currently focused session.
// Exported for tests that need to inspect focus state.
func (m *Model) Focused() string {
	return m.focused
}

// Sessions returns the session views map. Exported for tests.
func (m *Model) Sessions() map[string]*SessionView {
	return m.sessions
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	return nil
}

// getOrCreateSession returns the SessionView for id, creating it if absent.
func (m *Model) getOrCreateSession(id string, depth int) *SessionView {
	sv, ok := m.sessions[id]
	if !ok {
		sv = &SessionView{ID: id, Title: id, Depth: depth}
		m.sessions[id] = sv
		m.order = append(m.order, id)
	}
	return sv
}

// syncChatHeight recomputes the chat area height from the current window
// dimensions and pushes it to the chat component. This ensures methods like
// EnsureCursorVisible use the correct viewport size even before View() runs.
func (m *Model) syncChatHeight() {
	chatH := m.winH - editorMinHeight - 2 - m.stripHeight() - statusHeight - 2
	if chatH < 1 {
		chatH = 1
	}
	m.chat.SetMaxHeight(chatH)
}

// rebuildViewport refreshes the chat component state from the focused session.
// It preserves the current scroll position. Call m.chat.ScrollToBottom()
// explicitly before rebuildViewport at call sites that should force the view
// to the bottom (user submit, slash commands, session switching, cancel).
func (m *Model) rebuildViewport() {
	sv, ok := m.sessions[m.focused]
	if !ok {
		return
	}
	cur := -1
	if strings.TrimSpace(m.editor.Value()) == "" {
		m.clampCursor()
		cur = m.cursor
	}
	m.refreshSubagentInfo()
	m.chat.SetTimeline(&sv.Timeline)
	m.chat.SetCursor(cur)
}

// mainSession returns the view of the session the agent runs.
func (m *Model) mainSession() *SessionView {
	return m.getOrCreateSession(m.mainID, 0)
}

// runActive reports whether the main run is in flight or has not sent its
// RunDone yet.
func (m *Model) runActive() bool {
	return m.mainSession().InFlight || m.mainRuns > 0
}

func (m *Model) cancelRun() {
	m.cancelRunWith("Cancelled")
}

// cancelRunWith cancels the main run, whichever view is focused. Subagents
// run inside the main run's context, so they stop with it.
func (m *Model) cancelRunWith(statusMsg string) {
	if m.slashCB.CancelSession != nil {
		m.slashCB.CancelSession(m.mainID)
	}
	main := m.mainSession()
	main.InFlight = false
	main.Timeline = append(main.Timeline, TimelineEntry{Kind: KindNotice, Text: "Cancelled."})
	for _, sv := range m.sessions {
		if sv.Depth > 0 {
			sv.InFlight = false
		}
	}
	m.denyAllApprovals()
	// Drain any pending steer so it does not leak into the next Run call.
	for _, ch := range []chan string{m.steerCh, m.childSteerCh} {
		if ch != nil {
			select {
			case <-ch:
			default:
			}
		}
	}
	// Messages the model never read go back into the editor, not lost.
	var unsent []string
	for _, id := range m.order {
		if sv := m.sessions[id]; sv != nil && sv.PendingSteer != "" {
			unsent = append(unsent, sv.PendingSteer)
			sv.PendingSteer = ""
		}
	}
	unsent = append(unsent, m.pendingMessages...)
	m.pendingMessages = m.pendingMessages[:0]
	m.restoreToEditor(unsent...)
	m.spinner.Stop()
	m.statusMsg = statusMsg
	m.chat.ScrollToBottom()
	m.rebuildViewport()
}

// restoreToEditor puts messages that were never sent back into the editor,
// ahead of any text already there, one per line.
func (m *Model) restoreToEditor(texts ...string) {
	if len(texts) == 0 {
		return
	}
	if cur := m.editor.Value(); strings.TrimSpace(cur) != "" {
		texts = append(texts, cur)
	}
	m.editor.SetValue(strings.Join(texts, "\n"))
}

// takePendingSteer clears the session's pending steer and returns it to the
// editor, for when the session's run ends before the agent read it. It also
// empties the steer channel so the text does not reach a later run.
func (m *Model) takePendingSteer(sv *SessionView, ch chan string) {
	if sv.PendingSteer == "" {
		return
	}
	if ch != nil {
		select {
		case <-ch:
		default:
		}
	}
	m.restoreToEditor(sv.PendingSteer)
	sv.PendingSteer = ""
	m.statusMsg = "The model did not read your message; it is back in the editor"
}

// spinnerTickCmd schedules the next spinner tick unless one is already
// scheduled. Returns nil when a tick is in flight.
func (m *Model) spinnerTickCmd() tea.Cmd {
	if m.spinnerTicking {
		return nil
	}
	m.spinnerTicking = true
	return SpinnerTickCmd()
}

// isStreamDelta reports whether msg is a token or thinking delta, the only
// messages whose redraws may be deferred by the render throttle.
func isStreamDelta(msg tea.Msg) bool {
	ev, ok := msg.(agentEventMsg)
	return ok && (ev.Ev.Kind == agent.EventTokenDelta || ev.Ev.Kind == agent.EventThinkingDelta)
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Any message other than a stream delta must be reflected immediately,
	// so drop the cached frame.
	if !isStreamDelta(msg) {
		m.renderPending = false
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.winW = msg.Width
		m.winH = msg.Height
		m.editor.SetTermHeight(msg.Height)
		if co, ok := m.activeModal.(*ConfigOverlay); ok {
			co.SetMaxH(m.approvalMaxHeight())
		}

	case spinnerTickMsg:
		m.spinnerTicking = false
		if m.spinner.Active() {
			m.spinner.Tick()
			if m.focusedChildRunning() {
				m.refreshSubagentInfo()
			}
			return m, m.spinnerTickCmd()
		}

	case approvalReqMsg:
		if cmd := m.handleApprovalReq(msg); cmd != nil {
			return m, cmd
		}

	case mouseHintExpiredMsg:
		m.mouseHintUntil = time.Time{}

	case wheelFlushMsg:
		m.wheelPending = false
		delta := m.wheelDelta
		m.wheelDelta = 0
		switch {
		case delta < 0:
			m.chat.DisableAutoScroll(m.winW)
			m.chat.ScrollUp(-delta)
		case delta > 0:
			m.chat.DisableAutoScroll(m.winW)
			m.chat.ScrollDown(delta)
			m.chat.ReEnableAutoScrollIfAtBottom(m.winW)
		}
		return m, nil

	case tea.MouseMsg:
		switch msg.Button {
		case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
			if msg.Button == tea.MouseButtonWheelUp {
				m.wheelDelta -= 3
			} else {
				m.wheelDelta += 3
			}
			if m.wheelPending {
				return m, nil
			}
			m.wheelPending = true
			return m, tea.Tick(wheelFlushInterval, func(time.Time) tea.Msg { return wheelFlushMsg{} })
		case tea.MouseButtonLeft:
			m.mouseHintUntil = time.Now().Add(3 * time.Second)
			return m, tea.Tick(3*time.Second, func(time.Time) tea.Msg {
				return mouseHintExpiredMsg{}
			})
		}

	case tea.KeyMsg:
		mdl, cmd := m.handleKeyMsg(msg)
		if m.configEditScope != "" {
			scope := m.configEditScope
			m.configEditScope = ""
			switch scope {
			case "global":
				return mdl, openConfigEditor(m.configGlobalPath, scope)
			case "project":
				return mdl, openConfigEditor(m.configProjectPath, scope)
			case "wizard":
				current, _ := config.ReadObject(m.configGlobalPath)
				m.activeModal = NewConfigWizard(WizardOptions{
					Path:        m.configGlobalPath,
					ProjectPath: m.configProjectPath,
					Current:     current,
				},
					func() { m.activeModal = nil },
					func(path string) {
						// Modal stays open for the denylist offer.
						m.statusMsg = "Config saved. Restart gohome to apply changes."
					},
				)
			}
			return mdl, cmd
		}
		return mdl, cmd

	case fileSearchDebounceMsg:
		// Search only if typing has paused on this query.
		if m.fileSearching && msg.query == m.fileSearch.query {
			return m, searchFilesCmd(msg.query)
		}
		return m, nil

	case FileSearchResultMsg:
		if m.fileSearching {
			m.fileSearch.SetResults(msg.Query, msg.Results)
		}

	case renderThrottleMsg:
		m.lastRenderTime = time.Now()
		m.rebuildViewport()

	case agentEventMsg:
		if cmd := m.handleAgentEvent(msg); cmd != nil {
			return m, cmd
		}

	case externalEditorMsg:
		m.handleExternalEditorResult(msg)

	case ConfigEditMsg:
		if msg.Err != nil {
			m.statusMsg = fmt.Sprintf("editor: %v", msg.Err)
		} else {
			m.statusMsg = "Config saved. Restart gohome to apply changes."
		}
	}

	return m, nil
}

// timelineEntryText returns the plain-text content of a TimelineEntry for
// clipboard purposes.
func timelineEntryText(e TimelineEntry) string {
	switch e.Kind {
	case KindUser, KindAssistant, KindThinking, KindNotice:
		return e.Text
	case KindTool:
		var sb strings.Builder
		fmt.Fprintf(&sb, "[tool] %s", e.ToolName)
		if e.Text != "" {
			fmt.Fprintf(&sb, "\nargs: %s", e.Text)
		}
		if e.ToolResult != "" {
			fmt.Fprintf(&sb, "\nresult: %s", e.ToolResult)
		}
		return sb.String()
	default:
		return e.Text
	}
}

// keyRune returns the single rune for a KeyRunes message, or 0 if the message
// carries zero or more than one rune.
func keyRune(msg tea.KeyMsg) rune {
	if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 {
		return msg.Runes[0]
	}
	return 0
}

// AddTimelineEntry appends an entry to the named session's timeline.
// It creates the session if it does not exist. Used in tests and by Update.
func (m *Model) AddTimelineEntry(sessionID string, e TimelineEntry) {
	sv := m.getOrCreateSession(sessionID, 1)
	sv.Timeline = append(sv.Timeline, e)
	if sessionID == m.focused {
		m.chat.ScrollToBottom()
		m.rebuildViewport()
	}
}

// shortSummary produces a short single-line summary of a (possibly multi-line)
// string. If the string is a single line (no newlines), it is returned as-is
// (truncated to 60 chars). If multi-line, returns "N lines".
func shortSummary(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) == 1 {
		if VisualWidth(s) > 60 {
			return TruncateText(s, 57) + "..."
		}
		return s
	}
	return fmt.Sprintf("%d lines", len(lines))
}

// clampCursor ensures m.cursor is within the valid range for the focused session.
func (m *Model) clampCursor() {
	sv, ok := m.sessions[m.focused]
	if !ok || len(sv.Timeline) == 0 {
		m.cursor = 0
		return
	}
	n := len(sv.Timeline)
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= n {
		m.cursor = n - 1
	}
}

// View implements tea.Model.
func (m *Model) View() string {
	// Guard against zero-size window (no WindowSizeMsg received yet).
	if m.winW <= 0 {
		return "gohome"
	}
	// A throttled delta is pending: reuse the last frame.
	if m.renderPending && m.lastView != "" {
		return m.lastView
	}
	m.lastView = m.render()
	return m.lastView
}

// render builds the full screen. Called by View.
func (m *Model) render() string {

	var sections []string

	if m.stripHeight() > 0 {
		sections = append(sections, m.sessionStrip(m.winW))
	}

	if nl := m.notificationLine(); nl != "" {
		sections = append(sections, m.theme.Notification.Render(nl))
	}

	if to, ok := m.activeModal.(*TokensOverlay); ok {
		sections = append(sections, strings.Join(to.Render(m.winW), "\n"))
		sections = append(sections, m.statusBar())
		return strings.Join(sections, "\n")
	}

	if ho, ok := m.activeModal.(*HelpOverlay); ok {
		ho.SetMaxH(m.overlayHeight())
		sections = append(sections, strings.Join(ho.Render(m.winW), "\n"))
		sections = append(sections, m.statusBar())
		return strings.Join(sections, "\n")
	}

	// Sections below the chat, built first so the chat can be sized to fit.
	var below []string
	if t := m.spinnerText(m.now()); t != "" {
		m.spinner.SetMessage(t)
	}
	if spinnerLines := m.spinner.Render(m.winW); len(spinnerLines) > 0 {
		below = append(below, strings.Join(spinnerLines, "\n"))
	}
	if m.fileSearching {
		if popupLines := m.fileSearch.Render(m.winW); len(popupLines) > 0 {
			below = append(below, strings.Join(popupLines, "\n"))
		}
	}
	steer := ""
	if sv := m.sessions[m.focused]; sv != nil {
		steer = sv.PendingSteer
	}
	if pendingLines := m.pending.Render(m.winW, steer); len(pendingLines) > 0 {
		below = append(below, strings.Join(pendingLines, "\n"))
	}
	if m.statusMsg != "" {
		below = append(below, m.statusMsg)
	}
	below = append(below, m.renderInputRegion())

	// Chat area: the usual height, capped so the frame fits the window.
	// The status bar is always one line (statusHeight) and is rendered after
	// the chat because its scroll hint reads chat state set by Render.
	chatH := m.winH - editorMinHeight - 2 - m.stripHeight() - statusHeight - 2
	if avail := m.winH - countLines(sections) - countLines(below) - statusHeight; avail < chatH {
		chatH = avail
	}
	if chatH < 1 {
		chatH = 1
	}
	m.chat.SetMaxHeight(chatH)
	if sv, ok := m.sessions[m.focused]; ok {
		m.chat.SetTimeline(&sv.Timeline)
	}
	if chatLines := m.chat.Render(m.winW); len(chatLines) > 0 {
		sections = append(sections, strings.Join(chatLines, "\n"))
	}

	sections = append(sections, below...)
	sections = append(sections, m.statusBar())
	return strings.Join(sections, "\n")
}

// approvalMaxHeight is the line budget for the approval box. It is 0 (no
// limit) only while the terminal height is unknown.
func (m *Model) approvalMaxHeight() int {
	if m.winH <= 0 {
		return 0
	}
	return max(m.winH-m.stripHeight()-statusHeight-2, 1)
}

// renderInputRegion renders the swappable input slot: approval prompt,
// modal, completed label, or the editor.
func (m *Model) renderInputRegion() string {
	if m.activeApproval != nil {
		return renderApprovalOverlay(m.activeApproval, m.winW, m.approvalMaxHeight(), m.focused)
	}
	if m.activeModal != nil {
		return strings.Join(m.activeModal.Render(m.winW), "\n")
	}
	if sv, ok := m.sessions[m.focused]; ok && sv.Completed {
		return lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Render("[Session complete]")
	}
	var parts []string
	if palette := m.slashPalette(); palette != "" {
		parts = append(parts, palette)
	}
	m.editor.SetTermHeight(m.winH)
	parts = append(parts, strings.Join(m.editor.Render(m.winW), "\n"))
	return strings.Join(parts, "\n")
}

// countLines returns the number of terminal lines the joined sections use.
func countLines(sections []string) int {
	n := 0
	for _, s := range sections {
		n += strings.Count(s, "\n") + 1
	}
	return n
}

// Chat returns the chat component (exported for tests).
func (m *Model) Chat() *ChatComponent { return m.chat }

// MouseEnabled returns whether mouse tracking is currently enabled (exported for tests).
func (m *Model) MouseEnabled() bool { return m.mouseEnabled }

// Yolo returns current yolo mode state (exported for tests).
func (m *Model) Yolo() bool {
	return m.yolo
}

// Auto returns current auto mode state.
func (m *Model) Auto() bool {
	return m.auto
}

// StatusMsg returns the current transient status message (exported for tests).
func (m *Model) StatusMsg() string {
	return m.statusMsg
}

// ShowTokens returns whether the tokens overlay is displayed (exported for tests).
func (m *Model) ShowTokens() bool {
	_, ok := m.activeModal.(*TokensOverlay)
	return ok
}

// OpenTokensOverlay opens the /tokens overlay. Used in tests to set this state
// synchronously without going through the textarea input path.
func (m *Model) OpenTokensOverlay() {
	sv := m.sessions[m.focused]
	if sv == nil {
		return
	}
	m.activeModal = NewTokensOverlay(sv, m.modelName, m.contextWindow, func() { m.activeModal = nil })
}

// SetPendingMessages sets the pending message queue (exported for tests).
func (m *Model) SetPendingMessages(msgs []string) {
	m.pendingMessages = msgs
}

// GetPendingMessages returns the pending message queue (exported for tests).
func (m *Model) GetPendingMessages() []string {
	return m.pendingMessages
}

// ShowHelp returns whether the help overlay is displayed (exported for tests).
func (m *Model) ShowHelp() bool {
	_, ok := m.activeModal.(*HelpOverlay)
	return ok
}

// OpenHelpOverlay opens the help overlay. Used in tests to set this state
// synchronously without going through the key input path.
func (m *Model) OpenHelpOverlay() {
	m.activeModal = NewHelpOverlay(m.overlayHeight(), func() { m.activeModal = nil })
}

// overlayHeight is the height of a text overlay (help, system prompt).
func (m *Model) overlayHeight() int {
	return max(m.winH-m.stripHeight()-statusHeight-2, 1)
}
