package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

type subagentInfo struct {
	State     subagentState
	Reason    string
	Task      string
	Tools     int
	Elapsed   time.Duration
	CtxPct    int
	CtxTokens int
	TPS       float64
	Tail      [2]string
}

const minTaskWidth = 12

func firstLine(s string) string {
	s = sanitizeText(s)
	if first, _, ok := strings.Cut(s, "\n"); ok {
		s = first
	}
	return strings.TrimSpace(expandTabs(s))
}

func (m *Model) subagentInfoFor(parentID string, e *TimelineEntry) subagentInfo {
	var info subagentInfo
	info.State, info.Reason = m.subagentStateOf(parentID, e)
	arg, _ := rawToolArg("subagent", e.Text)
	info.Task = firstLine(arg)

	child, ok := m.sessions[e.ChildSessionID]
	if e.ChildSessionID == "" || !ok {
		return info
	}
	if info.Task == "" {
		info.Task = firstLine(child.Task)
	}
	var tools []*TimelineEntry
	for i := range child.Timeline {
		c := &child.Timeline[i]
		switch {
		case c.Kind == KindTool && c.ToolName != "returned":
			tools = append(tools, c)
		case c.Kind == KindStats && c.TurnStats != nil:
			info.TPS = c.TurnStats.TPS
		}
	}
	info.Tools = len(tools)

	if info.State == stateRunning {
		if !child.StartedAt.IsZero() {
			info.Elapsed = m.now().Sub(child.StartedAt).Truncate(100 * time.Millisecond)
		}
	} else if !child.StartedAt.IsZero() && !child.EndedAt.IsZero() {
		info.Elapsed = child.EndedAt.Sub(child.StartedAt)
	}

	info.CtxTokens = child.Usage.Total()
	if info.CtxTokens > 0 && m.contextWindow > 0 {
		info.CtxPct = int(math.Round(float64(info.CtxTokens) * 100 / float64(m.contextWindow)))
	}

	if info.State == stateRunning {
		if len(tools) > 2 {
			tools = tools[len(tools)-2:]
		}
		for i, c := range tools {
			info.Tail[i] = toolHeaderText(*c)
		}
	}
	return info
}

func (m *Model) refreshSubagentInfo() {
	sv, ok := m.sessions[m.focused]
	if !ok {
		return
	}
	for i := range sv.Timeline {
		e := &sv.Timeline[i]
		if e.Kind != KindTool || e.ToolName != "subagent" {
			continue
		}
		if info := m.subagentInfoFor(m.focused, e); e.Subagent == nil || *e.Subagent != info {
			e.Subagent = &info
		}
	}
}

func (m *Model) focusedChildRunning() bool {
	for child, parent := range m.childToParent {
		if parent != m.focused {
			continue
		}
		if sv, ok := m.sessions[child]; ok && sv.ChildRunning {
			return true
		}
	}
	return false
}

func toolHeaderText(e TimelineEntry) string {
	if arg := toolHeaderArg(e); arg != "" {
		return e.ToolName + " " + arg
	}
	return e.ToolName
}

var subagentMarks = map[subagentState]string{
	stateWaiting:   "○",
	stateRunning:   "◐",
	stateDone:      "✓",
	stateFailed:    "✗",
	stateStopped:   "■",
	stateCancelled: "■",
	stateSkipped:   "–",
	stateParked:    "○",
}

func subagentMarkStyle(st subagentState) lipgloss.Style {
	switch st {
	case stateDone:
		return tlTheme.OKMarker
	case stateFailed:
		return tlTheme.ErrMarker
	case stateRunning, stateParked:
		return tlTheme.PendingMarker
	case stateWaiting, stateSkipped:
		return tlTheme.Hint
	}
	return lipgloss.NewStyle()
}

func subagentStats(info subagentInfo, drop int) []string {
	stats := []string{string(info.State)}
	switch info.State {
	case stateWaiting:
		return stats
	case stateSkipped:
		if info.Reason != "" {
			stats = append(stats, info.Reason)
		}
		return stats
	}
	if info.Tools == 1 {
		stats = append(stats, "1 tool")
	} else {
		stats = append(stats, fmt.Sprintf("%d tools", info.Tools))
	}
	if info.Elapsed > 0 {
		stats = append(stats, formatElapsed(info.Elapsed))
	}
	switch {
	case info.CtxTokens == 0 || drop >= 3:
	case drop == 2:
		stats = append(stats, fmt.Sprintf("ctx %d%%", info.CtxPct))
	default:
		stats = append(stats, fmt.Sprintf("ctx %s (%d%%)", formatTokens(info.CtxTokens), info.CtxPct))
	}
	if info.TPS > 0 && drop < 1 {
		stats = append(stats, fmt.Sprintf("%d tok/s", int(math.Round(info.TPS))))
	}
	switch info.State {
	case stateFailed:
		if info.Reason != "" {
			stats = append(stats, info.Reason)
		}
	case stateStopped:
		stats = append(stats, "you denied a call")
	case stateParked:
		stats = append(stats, "waiting for you")
	}
	return stats
}

func renderSubagentLine(info subagentInfo, width int) []string {
	width = max(width, 1)
	const name = "subagent"
	mark := subagentMarks[info.State]
	prefixW := VisualWidth(mark) + 1 + len(name) + 2

	task := info.Task
	taskW := VisualWidth(task)
	fits := func(taskW int, stats string) bool {
		w := prefixW + VisualWidth(stats)
		if task != "" {
			w += taskW + 2
		}
		return w <= width
	}
	var stats string
	for drop := 0; drop <= 3; drop++ {
		stats = strings.Join(subagentStats(info, drop), " · ")
		if fits(min(taskW, minTaskWidth), stats) {
			break
		}
	}
	if !fits(taskW, stats) && task != "" {
		room := max(width-prefixW-2-VisualWidth(stats), minTaskWidth)
		if taskW > room {
			task = TruncateText(task, room-1) + "…"
		}
	}

	markStyle := subagentMarkStyle(info.State)
	nameStyle, taskStyle, statsStyle := tlTheme.ToolName, lipgloss.NewStyle(), tlTheme.Hint
	if info.State == stateWaiting || info.State == stateSkipped {
		nameStyle, taskStyle = tlTheme.Hint, tlTheme.Hint
	}
	room := width - prefixW
	if task != "" {
		room -= VisualWidth(task) + 2
	}
	for VisualWidth(stats) > room {
		i := strings.LastIndex(stats, " · ")
		if i < 0 {
			break
		}
		stats = stats[:i]
	}
	if VisualWidth(stats) > room {
		stats = strings.TrimRight(TruncateText(stats, room), " ·")
	}

	line := markStyle.Render(mark) + " " + nameStyle.Render(name)
	if task != "" {
		line += "  " + taskStyle.Render(task)
	}
	if stats != "" {
		line += "  " + statsStyle.Render(stats)
	}
	lines := []string{TruncateText(line, width)}

	if info.State != stateRunning {
		return lines
	}
	var tail []string
	for _, h := range info.Tail {
		if h != "" {
			tail = append(tail, h)
		}
	}
	for i, h := range tail {
		g := gutterMid
		if i == len(tail)-1 {
			g = gutterEnd
		}
		l := "    " + tlTheme.Gutter.Render(g) + " " + tlTheme.Shadow.Render(h)
		lines = append(lines, TruncateText(l, width))
	}
	return lines
}

func formatElapsed(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Truncate(100*time.Millisecond).Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", d/time.Minute, (d%time.Minute)/time.Second)
	}
	return fmt.Sprintf("%dh%02dm", d/time.Hour, (d%time.Hour)/time.Minute)
}
