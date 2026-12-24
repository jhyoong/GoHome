package tui

import (
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// ViewerState is what a watched background run is doing.
type ViewerState string

const (
	ViewerRunning ViewerState = "running"
	// ViewerStopping is a running run that was told to stop.
	ViewerStopping ViewerState = "stopping"
	// ViewerParked is a run that waits at a call for the user's approval.
	ViewerParked   ViewerState = "parked"
	ViewerFinished ViewerState = "finished"
	// ViewerLost is a run whose process ended without a clean stop.
	ViewerLost ViewerState = "lost"
)

// ViewerStatus is what the viewer knows about the run it watches.
type ViewerStatus struct {
	State        ViewerState
	LastActivity time.Time
	PID          int
	Policy       string
	ParkedCall   string // summary of the parked call, e.g. "shell: rm -rf build/"
	Changed      bool   // the views below must be loaded again
	History      []common.Message
	Children     []*session.Session
	Usage        common.Usage // of the last reply of the session
	TakeOver     bool         // the lock is free: the viewer should end so runTUI can resume
}

// ViewerCallbacks connect the viewer to the run. Both are called outside
// Update, so they may read files.
type ViewerCallbacks struct {
	Poll func() (ViewerStatus, error) // called every second
	Stop func() error                 // sends SIGINT to the background process
}

// viewerPollInterval is the time from the answer of one poll to the next poll.
const viewerPollInterval = time.Second

// viewer is the state of the read-only view of a background run.
type viewer struct {
	cb     ViewerCallbacks
	status ViewerStatus // the newest answer of Poll

	// stopping and stopErr are about the run that Stop was called for. Both
	// are cleared when a poll says that it does not run any more.
	stopping bool
	stopErr  error // of the last Stop

	pollErr error          // of the last poll
	confirm *viewerConfirm // the open confirmation, or nil

	ended    bool // the program is quitting: every later message is dropped
	takeOver bool
}

// viewerConfirm is the question shown for s (stop the run) and q (quit).
type viewerConfirm struct {
	quit     bool
	selected int
}

type (
	viewerTickMsg struct{}
	viewerPollMsg struct {
		status ViewerStatus
		err    error
	}
	viewerStopMsg struct{ err error }
)

// StartViewer puts the Model in viewer mode for session sessionID, which a
// background process runs. first is the state to show now. The Model then only
// shows the session: nothing reaches the agent, and a parked call is not
// asked about. Call it before the program runs: Init starts the polling.
func (m *Model) StartViewer(sessionID string, cb ViewerCallbacks, first ViewerStatus) {
	m.viewer = &viewer{cb: cb, status: first}
	m.loadViewer(sessionID, first)
	m.focusLastEntry(sessionID)
}

// loadViewer replaces all views with the history, children and usage of st.
func (m *Model) loadViewer(sessionID string, st ViewerStatus) {
	m.dropOtherSessions(sessionID)
	m.loadSessionViews(sessionID, st.History, st.Children, st.live())
	m.SetSessionUsage(sessionID, st.Usage)
}

// ViewerTakeOver reports whether the viewer ended because the run did, so
// that this process should open the session.
func (m *Model) ViewerTakeOver() bool { return m.viewer != nil && m.viewer.takeOver }

// endViewer quits the program.
func (m *Model) endViewer(takeOver bool) tea.Cmd {
	m.viewer.ended = true
	m.viewer.takeOver = takeOver
	return tea.Quit
}

// viewerTick returns the command that starts the next poll. Only Init and the
// answer of a poll call it, so polls never overlap.
func viewerTick() tea.Cmd {
	return tea.Tick(viewerPollInterval, func(time.Time) tea.Msg { return viewerTickMsg{} })
}

// live reports whether a process still has the session, so that an open call
// or a child without an end is still running.
func (s ViewerStatus) live() bool { return s.State != ViewerFinished && s.State != ViewerLost }

// state is the state to show.
func (v *viewer) state() ViewerState {
	if v.stopping {
		return ViewerStopping
	}
	return v.status.State
}

// updateViewer handles msg in viewer mode. handled is false for messages that
// the normal Update should take: window size and mouse. All others that the
// viewer does not know are dropped here, such as pastes.
func (m *Model) updateViewer(msg tea.Msg) (cmd tea.Cmd, handled bool) {
	v := m.viewer
	if v.ended {
		return nil, true
	}
	switch msg := msg.(type) {
	case viewerTickMsg:
		return func() tea.Msg {
			st, err := v.cb.Poll()
			return viewerPollMsg{st, err}
		}, true
	case viewerPollMsg:
		return m.viewerPolled(msg), true
	case viewerStopMsg:
		if msg.err != nil && v.stopping {
			v.stopping = false
			v.stopErr = msg.err
		}
		return nil, true
	case tea.KeyPressMsg:
		return m.handleViewerKey(msg), true
	case tea.WindowSizeMsg, tea.MouseWheelMsg, wheelFlushMsg, tea.MouseClickMsg, mouseHintExpiredMsg:
		return nil, false
	}
	return nil, true
}

// viewerPolled shows the answer of a poll and schedules the next one, or ends
// the viewer when the session is free. An open confirmation holds that back:
// the approval prompt that can follow a take-over uses the same keys, so an
// answer meant for the confirmation could allow the parked call.
func (m *Model) viewerPolled(msg viewerPollMsg) tea.Cmd {
	v := m.viewer
	v.pollErr = msg.err
	if msg.err != nil {
		return viewerTick()
	}
	v.status = msg.status
	if v.status.State != ViewerRunning {
		v.stopping = false
		v.stopErr = nil
	}
	if v.status.Changed {
		m.reloadViewer()
	} else {
		m.rebuildViewport() // the elapsed time of running subagents
	}
	if v.status.TakeOver && v.confirm == nil {
		return m.endViewer(true)
	}
	return viewerTick()
}

// reloadViewer replaces all views with the polled history and children. It
// keeps the focused view, scroll positions, cursors and expanded entries.
func (m *Model) reloadViewer() {
	m.saveView()
	gap := m.chat.scrollGap()
	focused := m.focused
	old := make(map[string]SessionView, len(m.sessions))
	for id, sv := range m.sessions {
		old[id] = *sv
	}
	m.loadViewer(m.mainID, m.viewer.status)
	for id, sv := range m.sessions {
		if prev, ok := old[id]; ok {
			keepView(sv, &prev)
		}
	}
	if m.sessions[focused] == nil {
		focused = m.mainID
		gap = 0
	}
	m.showView(focused)
	if gap > 0 {
		m.chat.ScrollDown(gap)
	}
}

// keepView gives the reloaded view sv the scroll position, the cursor, the
// expanded entries and the rendered lines of old. A view that followed the
// bottom with the cursor on the last entry goes on to the new last entry.
func keepView(sv, old *SessionView) {
	for i := range old.Timeline {
		e := &old.Timeline[i]
		j := findEntry(sv.Timeline, e, i)
		if j < 0 {
			continue
		}
		n := &sv.Timeline[j]
		if e.Kind == KindTool || e.Kind == KindThinking {
			n.Expanded = e.Expanded
		}
		n.keepCache(e)
	}
	if !old.viewSaved {
		return
	}
	last := len(sv.Timeline) - 1
	place := func(i int) int {
		if i >= 0 && i < len(old.Timeline) {
			if j := findEntry(sv.Timeline, &old.Timeline[i], i); j >= 0 {
				return j
			}
		}
		return min(i, last)
	}
	sv.viewSaved = true
	sv.view = old.view
	sv.view.Entry = place(old.view.Entry)
	sv.viewCursor = place(old.viewCursor)
	if old.view.Auto && old.viewCursor >= len(old.Timeline)-1 {
		sv.viewCursor = last
	}
}

// findEntry returns the index of entry e in tl, or -1. i is its index before
// the reload. It is still right unless compaction replaced earlier entries.
func findEntry(tl []TimelineEntry, e *TimelineEntry, i int) int {
	same := func(n TimelineEntry) bool {
		return n.Kind == e.Kind && n.ToolUseID == e.ToolUseID && n.Text == e.Text
	}
	if i < len(tl) && same(tl[i]) {
		return i
	}
	return slices.IndexFunc(tl, same)
}

// handleViewerKey handles all keys in viewer mode: the ones that move around a
// session, s, q and the open confirmation. Other keys do nothing.
func (m *Model) handleViewerKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.viewer
	m.statusMsg = ""
	key := msg.String()
	if key == "ctrl+c" {
		if v.confirm != nil && v.confirm.quit {
			return m.endViewer(false)
		}
		m.activeModal = nil
		v.confirm = &viewerConfirm{quit: true}
		return nil
	}
	if m.activeModal != nil { // the help
		return m.activeModal.HandleInput(msg)
	}
	if v.confirm != nil {
		return m.handleViewerConfirmKey(key)
	}
	switch key {
	case "s":
		if v.state() == ViewerRunning {
			v.confirm = &viewerConfirm{}
		}
	case "q":
		v.confirm = &viewerConfirm{quit: true}
	case "ctrl+right", "ctrl+shift+right", "ctrl+left", "ctrl+shift+left", "pgup", "pgdown", "ctrl+h":
		_, cmd := m.handleNormalKey(msg)
		return cmd
	case "up", "down", "left":
		m.handleTimelineKey(msg)
	case "enter":
		m.activateSelectedEntry()
	}
	return nil
}

// handleViewerConfirmKey handles a key while the confirmation is open.
func (m *Model) handleViewerConfirmKey(key string) tea.Cmd {
	c := m.viewer.confirm
	switch key {
	case "up", "down":
		c.selected = 1 - c.selected
	case "1":
		return m.confirmViewer()
	case "enter":
		if c.selected == 0 {
			return m.confirmViewer()
		}
		m.viewer.confirm = nil
	case "2", "esc":
		m.viewer.confirm = nil
	}
	return nil
}

// confirmViewer does what the open confirmation asks about. A run that parked
// or ended while the question was open is not stopped.
func (m *Model) confirmViewer() tea.Cmd {
	v := m.viewer
	quit := v.confirm.quit
	v.confirm = nil
	if quit {
		return m.endViewer(false)
	}
	if v.state() != ViewerRunning {
		return nil
	}
	v.stopping = true
	v.stopErr = nil
	return func() tea.Msg { return viewerStopMsg{v.cb.Stop()} }
}

const viewerTypeHint = "You can type when it parks or finishes."

// renderViewer renders the panel or the open confirmation, in place of the
// editor.
func (m *Model) renderViewer() string {
	if m.viewer.confirm != nil {
		return m.renderViewerConfirm()
	}
	v := m.viewer
	w := panelTextWidth(m.winW)
	state := v.state()
	plain := lipgloss.NewStyle()

	activity := []string{"Last activity " + activityAge(m.now(), v.status.LastActivity) + " ago"}
	if v.status.PID > 0 {
		activity = append(activity, fmt.Sprintf("pid %d", v.status.PID))
	}
	if v.status.Policy != "" {
		activity = append(activity, cutLine("policy: "+v.status.Policy, w))
	}
	info := []panelSection{textSection(plain, m.winW, joinParts(w, " · ", activity...))}
	var keys []panelKey
	stateStyle := tlTheme.PendingMarker
	switch state {
	case ViewerRunning, ViewerStopping:
		hint := textSection(tlTheme.Hint, m.winW, viewerTypeHint)
		hint.tight = true
		info = append(info, hint)
		if state == ViewerRunning {
			keys = append(keys, panelKey{"s stop the run", 0})
		}
		keys = append(keys, panelKey{"q quit", 0})
	case ViewerParked:
		info = []panelSection{{lines: []string{panelIndent + cutLine("Waiting for you: "+v.status.ParkedCall, w)}}}
		keys = []panelKey{{"Taking over...", 0}}
	case ViewerFinished:
		stateStyle = tlTheme.OKMarker
		info = append(info, textSection(plain, m.winW, "The run finished."))
		info[1].tight = true
		keys = []panelKey{{"Taking over...", 0}}
	case ViewerLost:
		stateStyle = tlTheme.ErrMarker
		info = append(info, textSection(plain, m.winW, "The background process ended without a clean stop."))
		info[1].tight = true
		keys = []panelKey{{"Resuming from the session file...", 0}}
	}
	fault := func(text string, err error) {
		if err != nil {
			info = append(info, panelSection{tight: true, lines: []string{panelIndent + tlTheme.ErrText.Render(cutLine(text+err.Error(), w))}})
		}
	}
	fault("Stop failed: ", v.stopErr)
	fault("Cannot read the session: ", v.pollErr)

	// The state matters more than the words before it.
	title := ""
	for _, t := range []string{"Watching a background run", "Background run"} {
		if VisualWidth(t)+VisualWidth(string(state))+panelTitleFrame <= m.winW {
			title = t
			break
		}
	}
	if title == "" {
		return m.viewerPanel(string(state), "", info, keys)
	}
	return m.viewerPanel(title, stateStyle.Render(string(state)), info, keys)
}

func (m *Model) renderViewerConfirm() string {
	v := m.viewer
	title, yes := "Stop the background run?", "Stop the run"
	info := "The run is cancelled. You can type when it has stopped."
	if v.confirm.quit {
		title, yes = "Quit the viewer?", "Quit the viewer"
		info = "The run goes on in the background. Watch it again with:"
	}
	switch v.state() {
	case ViewerRunning:
	case ViewerStopping:
		info = "The run is stopping. Open the session again with:"
	default:
		info = "The run has parked or ended."
		if v.confirm.quit {
			info += " Open the session again with:"
		}
	}
	sections := []panelSection{textSection(lipgloss.NewStyle(), m.winW, info)}
	if v.confirm.quit {
		command := textSection(tlTheme.ToolName, m.winW, "gohome --session "+oneLine(m.mainID))
		command.tight = true
		sections = append(sections, command)
	}
	sections = append(sections, choiceSection([]choice{{label: yes}, {label: "Keep watching"}}, v.confirm.selected, m.winW))
	return m.viewerPanel(title, "", sections, []panelKey{{"↑↓ choose", 2}, {"Enter confirm", 1}, {"Esc keep watching", 0}})
}

// viewerPanel draws the panel of the viewer. When the window is too low for
// all of it, the information goes first.
func (m *Model) viewerPanel(title, status string, sections []panelSection, keys []panelKey) string {
	room := m.overlayHeight()
	if m.statusMsg != "" {
		room--
	}
	p := panel{kind: panelInfo, title: title, status: status, sections: sections, keys: keys}
	return p.render(m.winW, max(room, 1))
}

// CallSummary describes a tool call for ViewerStatus.ParkedCall, for example
// "shell: make". The panel makes the text safe to show.
func CallSummary(tool, inputJSON string) string {
	arg, _ := rawToolArg(tool, inputJSON)
	if arg == "" {
		return tool
	}
	return tool + ": " + arg
}

// joinParts joins parts with sep. A part that would make the line wider than
// width starts a new line instead.
func joinParts(width int, sep string, parts ...string) string {
	out, col := parts[0], VisualWidth(parts[0])
	for _, p := range parts[1:] {
		if w := VisualWidth(sep + p); col+w <= width {
			out += sep + p
			col += w
			continue
		}
		out += "\n" + p
		col = VisualWidth(p)
	}
	return out
}

// oneLine makes text from the session or an error safe for the panel: no
// control sequences, and spaces for newlines and tabs.
func oneLine(s string) string {
	return onOneLine.Replace(sanitizeText(s))
}

// cutLine is oneLine cut to width columns.
func cutLine(s string, width int) string { return ellipsize(oneLine(s), width) }

// activityAge formats the time from at to now in whole seconds, minutes or
// hours. A zero time, or one in the future, gives "0s".
func activityAge(now, at time.Time) string {
	d := now.Sub(at)
	switch {
	case at.IsZero() || d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", d/time.Second)
	case d < time.Hour:
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return fmt.Sprintf("%dh", d/time.Hour)
}
