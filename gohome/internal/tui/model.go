package tui

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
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
	agent.TurnStats
	TPS float64
}

// TimelineEntry is a single item in a session's conversation history.
type TimelineEntry struct {
	Kind        string // KindUser | KindAssistant | KindThinking | KindTool | KindNotice | KindStats
	Text        string
	Images      []string // sanitized image labels, drawn under a user entry
	ToolName    string
	ToolUseID   string // LLM-assigned tool_use ID for matching results to calls
	ToolResult  string
	hasResult   bool // the tool result arrived, even if it is empty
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

	// stream builds Text while it streams. It is a pointer because entries
	// are copied by value. appendStreamText rebuilds it whenever it no
	// longer matches Text.
	stream *strings.Builder

	// md renders Text one markdown block at a time while it streams. Copies
	// of an entry share it; Render starts over when the text or width no
	// longer matches what it saw last.
	md *mdStream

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

// keepCache takes over the rendered lines of old, an entry with the same Kind,
// ToolUseID and Text from before a reload of the session file. It leaves e
// without a cache when something that cacheValid does not compare differs. The
// other such fields, for example DiffPreview, are not set for a loaded entry.
func (e *TimelineEntry) keepCache(old *TimelineEntry) {
	if old.cachedText != e.Text || old.cachedResult != e.ToolResult ||
		old.ToolName != e.ToolName || !slices.Equal(old.Images, e.Images) {
		return
	}
	e.cachedLines = old.cachedLines
	e.cachedWidth = old.cachedWidth
	e.cachedExpanded = old.cachedExpanded
	// Not the old strings: they would keep the previous load in memory.
	e.cachedText, e.cachedResult = e.Text, e.ToolResult
	e.cachedDiffStatus = old.cachedDiffStatus
	e.cachedSubagent = old.cachedSubagent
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
	StartedAt time.Time
	EndedAt   time.Time
	EndReason string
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

	// Set by checkContextWarnings so each context warning fires once per session.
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
	inputCh chan agent.UserInput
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

	// clipboardDir is where pasted images are saved. readClipboard reads the
	// clipboard. clipboardBusy is set while a read runs.
	clipboardDir  string
	readClipboard func(context.Context) (clip.Content, error)
	clipboardBusy bool

	settings config.Settings

	pendingMessages []string

	// lastSend is the newest input handed to a command (sendInputCmd).
	lastSend *inputSend

	// parkPending is set while the main session waits at a parked tool call
	// and the run that carries on from it has not started (startParkedRun).
	// modelMissing is set from the startup wizard until a model works.
	parkPending  bool
	modelMissing bool

	// detached is set when the session went to the background. The Model
	// then ignores all messages until the program quits.
	detached bool

	// viewer is set while the Model only watches a run of another process
	// (StartViewer).
	viewer *viewer

	// guardNextPrompt is set from the start of a parked run until its first
	// prompt, which then calls guardPrompts: the key that opened the
	// session, or one typed for the viewer, can still arrive.
	guardNextPrompt bool
	// promptsDeafUntil is the time until which prompts drop all
	// input but Ctrl+C (guardPrompts).
	promptsDeafUntil time.Time
	// lastInputAt is when the last key or paste arrived with no prompt open.
	lastInputAt time.Time
	// parkedCallID is the tool_use ID of the call the resumed session waited
	// at, or "". Ctrl+C at its prompt parks it again.
	parkedCallID string

	// cursor indexes the focused session's Timeline. When input is empty,
	// Up/Down move the cursor; Enter on a tool entry toggles expansion.
	cursor int

	// LLM and context window settings.
	modelName     string // LLM model name; "?" when empty
	configName    string // model config key name for status bar
	yolo          bool   // YOLO mode (skip approval)
	auto          bool   // AUTO mode (classifier approves safe calls)
	contextWindow int    // context window size; defaults to 128000

	// Git context for the status bar.
	gitBranch string

	// Approval and question state. At most one of the two is open.
	// activeApproval is the prompt currently displayed in the input region.
	// activeQuestion is a question shown there instead.
	// promptQueue holds waiting prompts in FIFO order (any session). While
	// the background menu is open, all of them wait here.
	activeApproval *approvalPrompt
	activeQuestion *questionPrompt
	promptQueue    []queuedPrompt

	// statusMsg is a transient message shown near the status bar.
	statusMsg string

	// contextNotice is the most recent context warning, shown on the
	// notification line.
	contextNotice string // most recent context warning for the notification line

	// lastCtrlC records the time of the most recent Ctrl+C press.
	// A second press within 500ms quits; a single press cancels the current turn.
	lastCtrlC time.Time

	// lastEsc records the time of the most recent Esc press during a run.
	// A second press within 500ms cancels the run.
	lastEsc time.Time

	sudoPasswordCache string

	mouseEnabled   bool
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
	// skillNames are the enabled skill names, offered after the built-in
	// commands in the slash palette.
	skillNames []string

	lastRenderTime time.Time
	renderPending  bool
	// throttleArmed is true while a renderThrottleMsg tick is scheduled.
	throttleArmed bool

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

	var inputCh chan agent.UserInput
	var steerCh, childSteerCh chan string
	if fe != nil {
		inputCh = fe.input
		steerCh = fe.steer
		childSteerCh = fe.childSteer
	} else {
		inputCh = make(chan agent.UserInput, 1)
	}

	m := &Model{
		sessions:      map[string]*SessionView{sessionID: main},
		readClipboard: clip.Read,
		order:         []string{sessionID},
		focused:       sessionID,
		childToParent: make(map[string]string),
		mainID:        sessionID,
		inputCh:       inputCh,
		steerCh:       steerCh,
		childSteerCh:  childSteerCh,
		mouseEnabled:  true,
		termProgram:   os.Getenv("TERM_PROGRAM"),
		goos:          runtime.GOOS,
		contextWindow: config.DefaultContextWindow,
		now:           time.Now,
		editor:        NewEditor(80, 24),
		spinner:       NewSpinner(),
		fileSearch:    NewFileSearchPopup(),
	}
	m.chat = NewChat(&main.Timeline, 20)
	return m
}

// SetActiveModel sets the model config name, the model name and the context
// window shown in the status bar. A context window of 0 or less means the
// default.
func (m *Model) SetActiveModel(cfgName, modelName string, contextWindow int) {
	m.modelMissing = false
	m.configName = cfgName
	m.modelName = modelName
	m.SetContextWindow(contextWindow)
}

// SetGitBranch sets the git branch displayed in the status bar.
func (m *Model) SetGitBranch(branch string) {
	m.gitBranch = branch
}

// SetYolo sets YOLO mode. When true the status bar shows a red [YOLO] badge.
// Turning it on turns AUTO mode off.
func (m *Model) SetYolo(yolo bool) {
	m.yolo = yolo
	if yolo {
		m.auto = false
	}
}

// SetAuto sets AUTO mode. When true the status bar shows an [AUTO] badge.
// Turning it on turns YOLO mode off.
func (m *Model) SetAuto(auto bool) {
	m.auto = auto
	if auto {
		m.yolo = false
	}
}

// SetSlashCallbacks registers the callbacks invoked by /new, /resume, /cancel,
// and /model slash commands.
func (m *Model) SetSlashCallbacks(cb SlashCallbacks) {
	m.slashCB = cb
}

// SetSkillNames sets the enabled skill names the slash palette offers.
func (m *Model) SetSkillNames(names []string) { m.skillNames = names }

func (m *Model) SetHomeDir(dir string)         { m.homeDir = dir }
func (m *Model) SetCWD(dir string)             { m.cwd = dir }
func (m *Model) SetSettings(s config.Settings) { m.settings = s }

// ShowStartupWizard opens the config wizard as a modal overlay. Called from
// runTUI when no model configs exist, or to repair a settings file that
// failed to load. onSave gets the saved path and the settings a repair
// could not keep. onCancel (may be nil) runs after the wizard closes
// without saving. There is no working model until SetActiveModel is called.
func (m *Model) ShowStartupWizard(opts WizardOptions, onSave func(path string, dropped []string), onCancel func()) {
	m.modelMissing = true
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

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	if m.viewer != nil {
		return viewerTick()
	}
	return m.startParkedRun()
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
	m.chat.SetMaxHeight(max(m.baseChatHeight(), 1))
}

// baseChatHeight is the usual chat height: the window minus the editor at
// its smallest (or the viewer panel), the session strip, the status bar and
// the lines around them.
func (m *Model) baseChatHeight() int {
	input := editorMinHeight + 2
	if m.viewer != nil {
		input = lipgloss.Height(m.renderViewer())
	}
	return m.winH - input - m.stripHeight() - statusHeight - 2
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
		m.slashCB.CancelSession()
	}
	main := m.mainSession()
	main.InFlight = false
	main.Timeline = append(main.Timeline, TimelineEntry{Kind: KindNotice, Text: "Cancelled."})
	for _, sv := range m.sessions {
		if sv.Depth > 0 {
			sv.InFlight = false
		}
	}
	m.dismissAllPrompts()
	// There is nothing left to send to the background.
	m.closeBackgroundMenu()
	// Drain any pending steer so it does not leak into the next Run call.
	drainSteer(m.steerCh)
	drainSteer(m.childSteerCh)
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
	drainSteer(ch)
	m.restoreToEditor(sv.PendingSteer)
	sv.PendingSteer = ""
	m.statusMsg = "The model did not read your message; it is back in the editor"
}

// drainSteer takes a waiting message off the steer channel ch and returns
// it, or "" if there is none. A nil ch has nothing to take.
func drainSteer(ch chan string) string {
	select {
	case text := <-ch:
		return text
	default:
		return ""
	}
}

// spinnerTickCmd schedules the next spinner tick unless one is already
// scheduled. Returns nil when a tick is in flight.
func (m *Model) spinnerTickCmd() tea.Cmd {
	if m.spinnerTicking {
		return nil
	}
	m.spinnerTicking = true
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg {
		return spinnerTickMsg{}
	})
}

// isStreamDelta reports whether msg is a token or thinking delta, the only
// messages whose redraws may be deferred by the render throttle.
func isStreamDelta(msg tea.Msg) bool {
	ev, ok := msg.(AgentEventMsg)
	return ok && isDelta(ev.Ev.Kind)
}

// isDelta reports whether kind is a token or thinking delta.
func isDelta(kind agent.EventKind) bool {
	return kind == agent.EventTokenDelta || kind == agent.EventThinkingDelta
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// The session went to the background and the program is quitting. An
	// agent event must not change anything now: the agent and the frontend
	// go on without the Model.
	if m.detached {
		return m, nil
	}
	// Any message other than a stream delta must be reflected immediately,
	// so drop the cached frame.
	if !isStreamDelta(msg) {
		m.renderPending = false
	}
	if m.viewer != nil {
		if cmd, handled := m.updateViewer(msg); handled {
			return m, cmd
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.winW = msg.Width
		m.winH = msg.Height
		m.editor.SetTermHeight(msg.Height)
		if e, ok := m.activeModal.(*SettingsEditor); ok {
			e.SetMaxH(m.approvalMaxHeight())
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

	case ApprovalReqMsg:
		m.handleApprovalReq(msg)

	case QuestionReqMsg:
		m.handleQuestionReq(msg)

	case mouseHintExpiredMsg:
		m.mouseHintUntil = time.Time{}

	case wheelFlushMsg:
		m.wheelPending = false
		if m.wheelDelta != 0 {
			m.scrollBy(m.wheelDelta)
		}
		m.wheelDelta = 0
		return m, nil

	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp, tea.MouseWheelDown:
			if msg.Button == tea.MouseWheelUp {
				m.wheelDelta -= 3
			} else {
				m.wheelDelta += 3
			}
			if m.wheelPending {
				return m, nil
			}
			m.wheelPending = true
			return m, tea.Tick(wheelFlushInterval, func(time.Time) tea.Msg { return wheelFlushMsg{} })
		}

	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			m.mouseHintUntil = m.now().Add(3 * time.Second)
			return m, tea.Tick(3*time.Second, func(time.Time) tea.Msg {
				return mouseHintExpiredMsg{}
			})
		}

	case clipboardPasteMsg:
		m.handleClipboardPaste(msg)
		return m, nil

	case tea.PasteMsg:
		return m, m.handlePaste(msg)

	case tea.KeyPressMsg:
		_, cmd := m.handleKeyMsg(msg)
		// The key may have closed the setup wizard, resumed a parked session
		// or picked a model.
		return m, tea.Batch(cmd, m.startParkedRun())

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
		m.throttleArmed = false
		m.lastRenderTime = time.Now()
		m.rebuildViewport()

	case AgentEventMsg:
		if cmd := m.handleAgentEvent(msg); cmd != nil {
			return m, cmd
		}

	case ExternalEditorMsg:
		m.handleExternalEditorResult(msg)

	case ConfigEditMsg:
		m.configEdited(msg)
	}

	return m, nil
}

// timelineEntryText returns the plain-text content of a TimelineEntry for
// clipboard purposes.
func timelineEntryText(e TimelineEntry) string {
	if e.Kind != KindTool {
		return e.Text
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "[tool] %s", e.ToolName)
	if e.Text != "" {
		fmt.Fprintf(&sb, "\nargs: %s", e.Text)
	}
	if e.ToolResult != "" {
		fmt.Fprintf(&sb, "\nresult: %s", e.ToolResult)
	}
	return sb.String()
}

// keyRune returns the rune when the key press carries exactly one rune of
// text, or 0 otherwise.
func keyRune(msg tea.KeyPressMsg) rune {
	if r, n := utf8.DecodeRuneInString(msg.Text); n > 0 && n == len(msg.Text) {
		return r
	}
	return 0
}

// typedText returns the text a key press types, or "" when it types none or
// Ctrl or Alt is held.
func typedText(msg tea.KeyPressMsg) string {
	if msg.Mod&(tea.ModCtrl|tea.ModAlt) != 0 {
		return ""
	}
	return msg.Text
}

// AddTimelineEntry appends an entry to the named session's timeline.
// It creates the session if it does not exist.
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

// View implements tea.Model. The frame always uses the alternate screen, and
// mouse capture follows mouseEnabled.
func (m *Model) View() tea.View {
	// Guard against zero-size window (no WindowSizeMsg received yet).
	if m.winW <= 0 {
		v := tea.NewView("gohome")
		v.AltScreen = true
		return v
	}
	// A throttled delta is pending: reuse the last frame.
	if !m.renderPending || m.lastView == "" {
		m.lastView = m.render()
	}
	v := tea.NewView(m.lastView)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeNone
	if m.mouseEnabled {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

// render builds the full screen. Called by View.
func (m *Model) render() string {

	var sections []string

	if m.stripHeight() > 0 {
		sections = append(sections, m.sessionStrip(m.winW))
	}

	if nl := m.notificationLine(); nl != "" {
		sections = append(sections, tlTheme.Notification.Render(nl))
	}

	// The tokens and help overlays take the whole space between the
	// notification line and the status bar. An open prompt shows instead,
	// because it takes the keys.
	if ho, ok := m.activeModal.(*HelpOverlay); ok {
		ho.SetMaxH(m.overlayHeight())
	}
	if !m.promptOpen() {
		switch m.activeModal.(type) {
		case *TokensOverlay, *HelpOverlay:
			sections = append(sections, strings.Join(m.activeModal.Render(m.winW), "\n"), m.statusBar())
			return strings.Join(sections, "\n")
		}
	}

	// Sections below the chat, built first so the chat can be sized to fit.
	var below []string
	if t := m.spinnerText(m.now()); t != "" {
		m.spinner.SetMessage(t)
	}
	m.spinner.noHint = m.promptOpen() // Esc answers the prompt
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
	if pendingLines := renderPending(m.winW, steer, m.pendingMessages); len(pendingLines) > 0 {
		below = append(below, strings.Join(pendingLines, "\n"))
	}
	if m.statusMsg != "" {
		below = append(below, strings.Join(WrapText(m.statusMsg, m.winW), "\n"))
	}
	// A prompt gets the lines that are left, less one for the chat. When too
	// few are left, it goes before the lines above it.
	free := m.winH - countLines(sections) - statusHeight - 1
	if m.promptOpen() && free-countLines(below) < minPromptHeight {
		below = nil
	}
	below = append(below, m.renderInputRegion(max(free-countLines(below), 1)))

	// Chat area: the usual height, capped so the frame fits the window.
	// The status bar is always one line (statusHeight) and is rendered after
	// the chat because its scroll hint reads chat state set by Render.
	avail := m.winH - countLines(sections) - countLines(below) - statusHeight
	m.chat.SetMaxHeight(max(min(m.baseChatHeight(), avail), 1))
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

// minPromptHeight is the room an approval or question box needs to be usable:
// the options, the key line, the border and a line or two of text.
const minPromptHeight = 12

// approvalMaxHeight is the line budget for the settings editor. It is 0 (no
// limit) only while the terminal height is unknown.
func (m *Model) approvalMaxHeight() int {
	if m.winH <= 0 {
		return 0
	}
	return m.overlayHeight()
}

// renderInputRegion renders the swappable input slot: approval or question,
// modal, completed label, or the editor. In viewer mode it is the panel.
// promptHeight is the most lines a prompt may use.
func (m *Model) renderInputRegion(promptHeight int) string {
	if m.viewer != nil {
		return m.renderViewer()
	}
	if m.winH <= 0 {
		promptHeight = 0 // the terminal height is not known: no limit
	}
	if m.activeApproval != nil {
		return renderApprovalOverlay(m.activeApproval, m.winW, promptHeight,
			m.promptSource(m.activeApproval.req.SessionID), m.promptStatus())
	}
	if m.activeQuestion != nil {
		return m.activeQuestion.render(m.winW, promptHeight,
			m.promptSource(m.activeQuestion.req.SessionID), m.promptStatus())
	}
	if bm, ok := m.activeModal.(*BackgroundMenu); ok {
		bm.maxH = promptHeight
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

// overlayHeight is the height of a text overlay (help, system prompt).
func (m *Model) overlayHeight() int {
	return max(m.winH-m.stripHeight()-statusHeight-2, 1)
}

// openHelpOverlay opens the help overlay.
func (m *Model) openHelpOverlay() {
	m.activeModal = NewHelpOverlay(m.overlayHeight(), func() { m.activeModal = nil })
}
