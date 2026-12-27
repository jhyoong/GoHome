// Package tui is the terminal interface.
package tui

import (
	"context"
	"fmt"
	"os"
	"runtime"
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
	KindReturned  = "returned"
	KindNotice    = "notice"
	KindStats     = "stats"
)

type TurnStatsData struct {
	agent.TurnStats
	TPS float64
}

type TimelineEntry struct {
	Kind        string
	Text        string
	Images      []string
	ToolName    string
	ToolUseID   string
	ToolResult  string
	Skip        common.SkipKind
	hasResult   bool
	Expanded    bool
	Status      string
	DiffPreview string

	Duration  time.Duration
	TurnStats *TurnStatsData

	ChildSessionID string
	Subagent       *subagentInfo

	streamTail string

	stream *strings.Builder

	md *mdStream

	cachedLines []string
	cachedKey   cacheKey
}

type cacheKey struct {
	width       int
	theme       int
	kind        string
	text        string
	images      string
	toolName    string
	toolResult  string
	expanded    bool
	status      string
	diffPreview string
	duration    time.Duration
	turnStats   *TurnStatsData
	subagent    subagentInfo
}

func (e *TimelineEntry) canExpand() bool {
	return e.Kind == KindTool || e.Kind == KindReturned || e.Kind == KindThinking
}

func (e *TimelineEntry) cacheKey(width int) cacheKey {
	k := cacheKey{
		width:       width,
		theme:       themeVersion,
		kind:        e.Kind,
		text:        e.Text,
		images:      strings.Join(e.Images, "\n"),
		toolName:    e.ToolName,
		toolResult:  e.ToolResult,
		expanded:    e.Expanded,
		status:      e.Status,
		diffPreview: e.DiffPreview,
		duration:    e.Duration,
		turnStats:   e.TurnStats,
	}
	if e.Subagent != nil {
		k.subagent = *e.Subagent
	}
	return k
}

func (e *TimelineEntry) cacheValid(width int) bool {
	return e.cachedLines != nil && e.cachedKey == e.cacheKey(width)
}

func (e *TimelineEntry) keepCache(old *TimelineEntry) {
	if k := e.cacheKey(old.cachedKey.width); k == old.cachedKey {
		e.cachedLines, e.cachedKey = old.cachedLines, k
	}
}

type SessionView struct {
	ID           string
	Depth        int
	Title        string
	Timeline     []TimelineEntry
	ChildRunning bool
	Completed    bool
	Usage        common.Usage
	StartedAt    time.Time
	EndedAt      time.Time
	EndReason    string
	Task         string
	PendingSteer string
	steerSeq     int

	activity activity

	view       chatScroll
	viewCursor int
	viewSaved  bool
}

const statusHeight = 1

const wheelFlushInterval = 16 * time.Millisecond

type wheelFlushMsg struct{}

type Model struct {
	sessions      map[string]*SessionView
	order         []string
	focused       string
	childToParent map[string]string

	mainID string
	run    runState

	editor       *EditorComponent
	chat         *ChatComponent
	spinner      *SpinnerComponent
	inputCh      chan agent.UserInput
	steerCh      chan string
	childSteerCh chan string
	winW         int
	winH         int

	fileSearch  *FileSearchPopup
	activeModal Interactive

	homeDir string
	cwd     string

	clipboardDir  string
	readClipboard func(context.Context) (clip.Content, error)
	clipboardBusy bool
	copyText      func(context.Context, string) error
	copyBusy      bool

	settings config.Settings

	pendingMessages []unsentMsg
	unsentCount     int

	lastSend *inputSend

	parkPending  bool
	modelMissing bool

	detached bool

	viewer *viewer

	guardNextPrompt  bool
	promptsDeafUntil time.Time
	lastInputAt      time.Time
	parkedCallID     string

	cursor int

	modelName     string
	configName    string
	yolo          bool
	auto          bool
	contextWindow int

	gitBranch string

	activeApproval *approvalPrompt
	activeQuestion *questionPrompt
	promptQueue    []queuedPrompt

	statusMsg string
	hint      statusHint

	lastCtrlC time.Time

	lastEsc time.Time

	sudoPasswordCache string

	mouseEnabled   bool
	mouseHintUntil time.Time

	wheelDelta   int
	wheelPending bool
	termProgram  string
	goos         string

	slashCB    SlashCallbacks
	skillNames []string

	lastRenderTime time.Time
	renderPending  bool
	throttleArmed  bool

	lastView string

	spinnerTicking bool

	now func() time.Time
}

type renderThrottleMsg struct{}

type mouseHintExpiredMsg struct{}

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
		copyText:      clip.Write,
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

func (m *Model) SetActiveModel(cfgName, modelName string, contextWindow int) {
	m.modelMissing = false
	m.configName = cfgName
	m.modelName = modelName
	m.SetContextWindow(contextWindow)
}

func (m *Model) SetGitBranch(branch string) {
	m.gitBranch = branch
}

func (m *Model) SetYolo(yolo bool) {
	m.yolo = yolo
	if yolo {
		m.auto = false
	}
}

func (m *Model) SetAuto(auto bool) {
	m.auto = auto
	if auto {
		m.yolo = false
	}
}

func (m *Model) SetSlashCallbacks(cb SlashCallbacks) {
	m.slashCB = cb
}

func (m *Model) SetSkillNames(names []string) { m.skillNames = names }

func (m *Model) SetHomeDir(dir string)         { m.homeDir = dir }
func (m *Model) SetCWD(dir string)             { m.cwd = dir }
func (m *Model) SetSettings(s config.Settings) { m.settings = s }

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
			saved = true
			if onSave != nil {
				onSave(path, w.Dropped())
			}
		},
	)
	m.activeModal = w
}

func (m *Model) ShowNotice(text string) {
	m.addNotice(m.focused, text)
}

func (m *Model) SetContextWindow(size int) {
	if size <= 0 {
		size = config.DefaultContextWindow
	}
	m.contextWindow = size
}

func (m *Model) Init() tea.Cmd {
	if m.viewer != nil {
		return viewerTick()
	}
	return m.startParkedRun()
}

func (m *Model) getOrCreateSession(id string, depth int) *SessionView {
	sv, ok := m.sessions[id]
	if !ok {
		sv = &SessionView{ID: id, Title: id, Depth: depth}
		m.sessions[id] = sv
		m.order = append(m.order, id)
	}
	return sv
}

func (m *Model) syncChatHeight() {
	m.chat.SetMaxHeight(max(m.baseChatHeight(), 1))
}

func (m *Model) baseChatHeight() int {
	input := editorMinHeight + 2
	if m.viewer != nil {
		input = lipgloss.Height(m.renderViewer())
	}
	return m.winH - input - m.stripHeight() - statusHeight - 2
}

func (m *Model) rebuildViewport() {
	sv, ok := m.sessions[m.focused]
	if !ok {
		return
	}
	cur := -1
	if m.timelineHasKeys() {
		m.clampCursor()
		cur = m.cursor
	}
	m.refreshSubagentInfo()
	m.chat.SetTimeline(&sv.Timeline)
	m.chat.SetCursor(cur)
}

func (m *Model) mainSession() *SessionView {
	return m.sessions[m.mainID]
}

func (m *Model) cancelRun() {
	m.cancelRunWith("Cancelled")
}

func (m *Model) cancelRunWith(statusMsg string) {
	if m.run == runStopping {
		m.dismissAllPrompts()
		m.closeBackgroundMenu()
		m.showHint(hintStopping, "Cancelled: "+stillStoppingMsg)
		if m.returnUnsent() {
			m.statusMsg = unsentBackMsg
		}
		return
	}
	m.stopRun()
	main := m.mainSession()
	main.Timeline = append(main.Timeline, TimelineEntry{Kind: KindNotice, Text: "Cancelled."})
	for _, sv := range m.sessions {
		if sv.Depth > 0 {
			sv.ChildRunning = false
		}
	}
	m.dismissAllPrompts()
	m.closeBackgroundMenu()
	var steers []unsentMsg
	for _, sv := range m.sessions {
		if steer, ok := m.takeBackSteer(sv, false); ok {
			steers = append(steers, steer)
		}
	}
	m.returnUnsent(steers...)
	m.statusMsg = statusMsg
	m.chat.ScrollToBottom()
	m.rebuildViewport()
}

func (m *Model) restoreToEditor(texts ...string) {
	if len(texts) == 0 {
		return
	}
	if cur := m.editor.Value(); strings.TrimSpace(cur) != "" {
		texts = append(texts, cur)
	}
	m.editor.SetValue(strings.Join(texts, "\n"))
}

func (m *Model) takePendingSteer(sv *SessionView) {
	if steer, ok := m.takeBackSteer(sv, true); ok {
		m.restoreToEditor(steer.text)
		m.statusMsg = "The model did not read your message; it is back in the editor"
	}
}

func drainSteer(ch chan string) string {
	select {
	case text := <-ch:
		return text
	default:
		return ""
	}
}

func (m *Model) spinnerTickCmd() tea.Cmd {
	if m.spinnerTicking {
		return nil
	}
	m.spinnerTicking = true
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg {
		return spinnerTickMsg{}
	})
}

func isStreamDelta(msg tea.Msg) bool {
	ev, ok := msg.(AgentEventMsg)
	return ok && isDelta(ev.Ev.Kind)
}

func isDelta(kind agent.EventKind) bool {
	return kind == agent.EventTokenDelta || kind == agent.EventThinkingDelta
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	before := m.editor.Value()
	_, cmd := m.update(msg)
	return m, tea.Batch(cmd, m.updateFileSearch(before))
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.detached {
		return m, nil
	}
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

	case clipboardCopyMsg:
		m.handleClipboardCopy(msg)

	case tea.PasteMsg:
		return m, m.handlePaste(msg)

	case tea.KeyPressMsg:
		_, cmd := m.handleKeyMsg(msg)
		return m, tea.Batch(cmd, m.startParkedRun())

	case fileSearchDebounceMsg:
		return m, m.fileSearch.search(msg.query)

	case FileSearchResultMsg:
		m.fileSearch.SetResults(msg.Query, msg.Results)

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

func keyRune(msg tea.KeyPressMsg) rune {
	if r, n := utf8.DecodeRuneInString(msg.Text); n > 0 && n == len(msg.Text) {
		return r
	}
	return 0
}

func typedText(msg tea.KeyPressMsg) string {
	if msg.Mod&(tea.ModCtrl|tea.ModAlt) != 0 {
		return ""
	}
	return msg.Text
}

func (m *Model) AddTimelineEntry(sessionID string, e TimelineEntry) {
	sv := m.sessions[sessionID]
	if sv == nil {
		return
	}
	if e.Kind == KindNotice {
		e.Text = sanitizeText(e.Text)
	}
	sv.Timeline = append(sv.Timeline, e)
	if sessionID == m.focused {
		m.chat.ScrollToBottom()
		m.rebuildViewport()
	}
}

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

func (m *Model) View() tea.View {
	if m.winW <= 0 {
		v := tea.NewView("gohome")
		v.AltScreen = true
		return v
	}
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

func (m *Model) headSections() []string {
	var sections []string

	if m.stripHeight() > 0 {
		sections = append(sections, m.sessionStrip(m.winW))
	}

	if nl := m.notificationLine(); nl != "" {
		sections = append(sections, tlTheme.Notification.Render(ellipsize(nl, m.winW)))
	}

	return sections
}

func (m *Model) render() string {
	sections := m.headSections()
	if ho, ok := m.activeModal.(*HelpOverlay); ok {
		ho.SetMaxH(m.overlayHeight())
	}
	if !m.promptOpen() {
		if to, ok := m.activeModal.(*TokensOverlay); ok {
			to.SetMaxH(m.winH - countLines(sections) - statusHeight)
		}
		switch m.activeModal.(type) {
		case *TokensOverlay, *HelpOverlay:
			sections = append(sections, strings.Join(m.activeModal.Render(m.winW), "\n"), m.statusBar())
			return strings.Join(sections, "\n")
		}
	}

	below, room := m.belowChat(sections)
	below = append(below, m.renderInputRegion(room))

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

func (m *Model) belowChat(head []string) (below []string, inputRoom int) {
	if t := m.spinnerText(m.now()); t != "" {
		m.spinner.SetMessage(t)
	}
	m.spinner.noHint = m.promptOpen()
	if spinnerLines := m.spinner.Render(m.winW); len(spinnerLines) > 0 {
		below = append(below, strings.Join(spinnerLines, "\n"))
	}
	if m.fileSearchOpen() {
		if popupLines := m.fileSearch.Render(m.winW); len(popupLines) > 0 {
			below = append(below, strings.Join(popupLines, "\n"))
		}
	}
	steer := ""
	if sv := m.sessions[m.focused]; sv != nil {
		steer = sv.PendingSteer
	}
	if pendingLines := renderPending(m.winW, steer, textsOf(m.pendingMessages)); len(pendingLines) > 0 {
		below = append(below, strings.Join(pendingLines, "\n"))
	}
	if status := m.statusText(); status != "" {
		below = append(below, strings.Join(WrapText(showLine(status), m.winW), "\n"))
	}
	free := m.winH - countLines(head) - statusHeight - 1
	_, dialog := m.activeModal.(heightLimited)
	if (dialog || m.promptOpen()) && free-countLines(below) < minPromptHeight {
		below = nil
	}
	return below, max(free-countLines(below), 1)
}

func (m *Model) layoutPrompt() {
	if m.winW > 0 && (m.promptOpen() || m.backgroundMenuOpen()) {
		_, room := m.belowChat(m.headSections())
		m.renderInputRegion(room)
	}
}

const minPromptHeight = 12

type heightLimited interface{ SetMaxH(h int) }

func (m *Model) renderInputRegion(promptHeight int) string {
	if m.viewer != nil {
		return m.renderViewer()
	}
	if m.winH <= 0 {
		promptHeight = 0
	}
	if m.activeApproval != nil {
		return renderApprovalOverlay(m.activeApproval, m.winW, promptHeight,
			m.promptSource(m.activeApproval.req.SessionID), m.promptStatus())
	}
	if m.activeQuestion != nil {
		return m.activeQuestion.render(m.winW, promptHeight,
			m.promptSource(m.activeQuestion.req.SessionID), m.promptStatus())
	}
	if d, ok := m.activeModal.(heightLimited); ok {
		d.SetMaxH(promptHeight)
	}
	if m.activeModal != nil {
		return strings.Join(m.activeModal.Render(m.winW), "\n")
	}
	if m.editorHidden() {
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

func countLines(sections []string) int {
	n := 0
	for _, s := range sections {
		n += strings.Count(s, "\n") + 1
	}
	return n
}

func (m *Model) overlayHeight() int {
	return max(m.winH-m.stripHeight()-statusHeight-2, 1)
}

func (m *Model) openHelpOverlay() {
	m.activeModal = NewHelpOverlay(m.overlayHeight(), func() { m.activeModal = nil })
}
