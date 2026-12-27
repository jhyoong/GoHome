package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

type ViewerState string

const (
	ViewerRunning  ViewerState = "running"
	ViewerStopping ViewerState = "stopping"
	ViewerParked   ViewerState = "parked"
	ViewerFinished ViewerState = "finished"
	ViewerLost     ViewerState = "lost"
)

type ViewerStatus struct {
	State        ViewerState
	LastActivity time.Time
	PID          int
	Policy       string
	ParkedCall   string
	Changed      bool
	History      []common.Message
	Children     []*session.Session
	Usage        common.Usage
	TakeOver     bool
}

type ViewerCallbacks struct {
	Poll func() (ViewerStatus, error)
	Stop func() error
}

const viewerPollInterval = time.Second

type viewer struct {
	cb     ViewerCallbacks
	status ViewerStatus

	stopping bool
	stopErr  error

	pollErr error
	confirm *viewerConfirm

	ended    bool
	takeOver bool
}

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

func (m *Model) StartViewer(sessionID string, cb ViewerCallbacks, first ViewerStatus) {
	m.viewer = &viewer{cb: cb, status: first}
	m.loadViewer(sessionID, first)
	m.focusLastEntry(sessionID)
}

func (m *Model) loadViewer(sessionID string, st ViewerStatus) {
	m.dropOtherSessions(sessionID)
	m.loadSessionViews(sessionID, st.History, st.Children, st.live())
	m.SetSessionUsage(sessionID, st.Usage)
}

func (m *Model) ViewerTakeOver() bool { return m.viewer != nil && m.viewer.takeOver }

func (m *Model) endViewer(takeOver bool) tea.Cmd {
	m.viewer.ended = true
	m.viewer.takeOver = takeOver
	return tea.Quit
}

func viewerTick() tea.Cmd {
	return tea.Tick(viewerPollInterval, func(time.Time) tea.Msg { return viewerTickMsg{} })
}

func (s ViewerStatus) live() bool { return s.State != ViewerFinished && s.State != ViewerLost }

func (v *viewer) state() ViewerState {
	if v.stopping {
		return ViewerStopping
	}
	return v.status.State
}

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
		m.rebuildViewport()
	}
	if v.status.TakeOver && v.confirm == nil {
		return m.endViewer(true)
	}
	return viewerTick()
}

func (m *Model) reloadViewer() {
	m.saveView()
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
	}
	m.showView(focused)
}

func keepView(sv, old *SessionView) {
	for i := range old.Timeline {
		e := &old.Timeline[i]
		j := findEntry(sv.Timeline, old.Timeline, i)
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
			if j := findEntry(sv.Timeline, old.Timeline, i); j >= 0 {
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

func findEntry(tl, old []TimelineEntry, i int) int {
	e := &old[i]
	same := func(n *TimelineEntry) bool {
		return n.Kind == e.Kind && n.ToolUseID == e.ToolUseID && n.Text == e.Text
	}
	if i < len(tl) && same(&tl[i]) {
		return i
	}
	later := 0
	for j := i + 1; j < len(old); j++ {
		if same(&old[j]) {
			later++
		}
	}
	found := -1
	for j := len(tl) - 1; j >= 0 && later >= 0; j-- {
		if same(&tl[j]) {
			found = j
			later--
		}
	}
	return found
}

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
	if m.activeModal != nil {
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
	below := func(style lipgloss.Style, text string) {
		s := textSection(style, m.winW, text)
		s.tight = true
		info = append(info, s)
	}
	var keys []panelKey
	stateStyle := tlTheme.PendingMarker
	switch state {
	case ViewerRunning, ViewerStopping:
		below(tlTheme.Hint, viewerTypeHint)
		if state == ViewerRunning {
			keys = append(keys, panelKey{"s stop the run", 0})
		}
		keys = append(keys, panelKey{"q quit", 0})
	case ViewerParked:
		info = []panelSection{{lines: []string{panelIndent + ellipsize("Waiting for you: "+showLine(v.status.ParkedCall), w)}}}
		keys = []panelKey{{"Taking over...", 0}}
	case ViewerFinished:
		stateStyle = tlTheme.OKMarker
		below(plain, "The run finished.")
		keys = []panelKey{{"Taking over...", 0}}
	case ViewerLost:
		stateStyle = tlTheme.ErrMarker
		below(plain, "The background process ended without a clean stop.")
		keys = []panelKey{{"Resuming from the session file...", 0}}
	}
	fault := func(text string, err error) {
		if err != nil {
			info = append(info, panelSection{tight: true, lines: []string{panelIndent + tlTheme.ErrText.Render(cutLine(text+err.Error(), w))}})
		}
	}
	fault("Stop failed: ", v.stopErr)
	fault("Cannot read the session: ", v.pollErr)

	title := ""
	for _, t := range []string{"Watching a background run", "Background run"} {
		if titleFits(t, string(state), m.winW) {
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

func (m *Model) viewerPanel(title, status string, sections []panelSection, keys []panelKey) string {
	room := m.overlayHeight()
	if m.statusMsg != "" {
		room--
	}
	p := panel{kind: panelInfo, title: title, status: status, sections: sections, keys: keys}
	return p.render(m.winW, max(room, 1))
}

func CallSummary(tool, inputJSON string) string {
	arg, _ := rawToolArg(tool, inputJSON)
	if arg == "" {
		return tool
	}
	return tool + ": " + arg
}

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

func oneLine(s string) string {
	return onOneLine.Replace(sanitizeText(s))
}

func cutLine(s string, width int) string { return ellipsize(oneLine(s), width) }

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
