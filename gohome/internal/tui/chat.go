package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
	"github.com/rivo/uniseg"
)

const maxCollapsedRows = 3

const (
	margin         = "  "
	markerDot      = "●"
	markerThinking = "✻"
	markerNotice   = "!"
	gutterMid      = "│"
	gutterEnd      = "└"
	selMarker      = "›"
)

var (
	tlTheme      = style.DefaultTimeline()
	themeVersion int
)

type ChatComponent struct {
	timeline   *[]TimelineEntry
	scrollTop  int
	maxHeight  int
	autoScroll bool
	cursor     int
	lay        *chatLayout
	pending    *chatScroll
	pendingAdj int
}

func NewChat(timeline *[]TimelineEntry, maxHeight int) *ChatComponent {
	return &ChatComponent{
		timeline:   timeline,
		maxHeight:  maxHeight,
		autoScroll: true,
		cursor:     -1,
	}
}

func (c *ChatComponent) SetMaxHeight(h int) { c.maxHeight = h }

func (c *ChatComponent) SetCursor(idx int) { c.cursor = idx }

func (c *ChatComponent) SetTimeline(t *[]TimelineEntry) {
	if c.timeline != t {
		c.lay = nil
	}
	c.timeline = t
}

func (c *ChatComponent) ScrollUp(n int) {
	if c.pending != nil {
		c.pendingAdj -= n
		c.autoScroll = false
		return
	}
	c.scrollTop = max(c.scrollTop-n, 0)
	c.autoScroll = false
}

func (c *ChatComponent) ScrollDown(n int) {
	if c.pending != nil {
		c.pendingAdj += n
		c.autoScroll = false
		return
	}
	c.scrollTop += n
	c.autoScroll = false
}

func (c *ChatComponent) ReEnableAutoScrollIfAtBottom(maxWidth int) {
	if c.autoScroll || c.timeline == nil || c.maxHeight <= 0 {
		return
	}
	total := c.countLines(maxWidth)
	if total <= c.maxHeight || c.scrollTop >= total-c.maxHeight {
		c.autoScroll = true
	}
}

func (c *ChatComponent) ScrollToBottom() {
	c.autoScroll = true
}

func (c *ChatComponent) IsAutoScroll() bool { return c.autoScroll }

func (c *ChatComponent) ScrollInfo(maxWidth int) (currentLine, totalLines int) {
	if c.timeline == nil || len(*c.timeline) == 0 {
		return 0, 0
	}
	totalLines = c.countLines(maxWidth)
	if totalLines <= c.maxHeight {
		return totalLines, totalLines
	}

	scrollTop := c.scrollTop
	if c.autoScroll {
		scrollTop = totalLines - c.maxHeight
	} else {
		scrollTop = min(scrollTop, totalLines-c.maxHeight)
	}
	scrollTop = max(scrollTop, 0)
	viewportBottom := min(scrollTop+c.maxHeight, totalLines)
	return viewportBottom, totalLines
}

func (c *ChatComponent) DisableAutoScroll(maxWidth int) {
	if !c.autoScroll {
		return
	}
	if c.timeline == nil || len(*c.timeline) == 0 || c.maxHeight <= 0 {
		c.autoScroll = false
		return
	}
	total := c.countLines(maxWidth)
	c.scrollTop = max(total-c.maxHeight, 0)
	c.autoScroll = false
}

func (c *ChatComponent) EnsureCursorVisible(maxWidth int) {
	if c.timeline == nil || c.cursor < 0 || c.cursor >= len(*c.timeline) {
		return
	}
	if c.maxHeight <= 0 {
		return
	}

	l := c.layout(maxWidth)
	cursorTop := l.starts[c.cursor]
	cursorHeight := l.counts[c.cursor]

	total := l.total
	if total <= c.maxHeight {
		return
	}

	effectiveTop := c.scrollTop
	if c.autoScroll {
		effectiveTop = total - c.maxHeight
	}

	needsAdjust := false
	if cursorHeight > c.maxHeight {
		if cursorTop < effectiveTop || cursorTop >= effectiveTop+c.maxHeight {
			c.scrollTop = cursorTop
			needsAdjust = true
		}
	} else if cursorTop < effectiveTop {
		c.scrollTop = cursorTop
		needsAdjust = true
	} else if cursorTop+cursorHeight > effectiveTop+c.maxHeight {
		c.scrollTop = cursorTop + cursorHeight - c.maxHeight
		needsAdjust = true
	}

	if needsAdjust {
		c.autoScroll = false
	}
}

func (c *ChatComponent) entryLineCount(e *TimelineEntry, maxWidth int) int {
	return len(c.entryLines(e, maxWidth))
}

func (c *ChatComponent) entryLines(e *TimelineEntry, maxWidth int) []string {
	if !e.cacheValid(maxWidth) {
		lines := c.renderEntry(e, maxWidth)
		if lines == nil {
			lines = []string{}
		}
		e.cachedLines = lines
		e.cachedWidth = maxWidth
		e.cachedExpanded = e.Expanded
		e.cachedText = e.Text
		e.cachedResult = e.ToolResult
		e.cachedDiffStatus = e.Status
		e.cachedSubagent = e.subagentOrZero()
		e.cachedTheme = themeVersion
	}
	return e.cachedLines
}

const sepSubagent = "tool:subagent"

func sepKind(e *TimelineEntry) string {
	if e.Kind == KindTool && e.ToolName == "subagent" {
		return sepSubagent
	}
	return e.Kind
}

func needsSeparator(kind, lastVisibleKind string) bool {
	if kind == sepSubagent && lastVisibleKind == sepSubagent {
		return false
	}
	return kind != KindStats && lastVisibleKind != KindThinking
}

func (c *ChatComponent) countLines(maxWidth int) int {
	if c.timeline == nil {
		return 0
	}
	return c.layout(maxWidth).total
}

func (c *ChatComponent) Render(maxWidth int) []string {
	if c.timeline == nil || len(*c.timeline) == 0 {
		return nil
	}

	tl := *c.timeline

	lay := c.layout(maxWidth)
	total := lay.total

	viewStart, viewEnd := 0, total
	if c.maxHeight > 0 && total > c.maxHeight {
		if c.autoScroll {
			viewStart = total - c.maxHeight
		} else {
			maxScroll := total - c.maxHeight
			c.scrollTop = min(c.scrollTop, maxScroll)
			c.scrollTop = max(c.scrollTop, 0)
			viewStart = c.scrollTop
		}
		viewEnd = min(viewStart+c.maxHeight, total)
	}

	var all []string
	selFrom, selTo := 0, 0
	allStartLine := -1
	for i := range tl {
		e := &tl[i]
		startLine := lay.starts[i]
		entryEnd := startLine + lay.counts[i]

		top := startLine
		if lay.sepBefore[i] {
			top--
		}

		if entryEnd <= viewStart || top >= viewEnd {
			continue
		}

		if lay.sepBefore[i] {
			if allStartLine < 0 {
				allStartLine = startLine - 1
			}
			all = append(all, "")
		}

		if allStartLine < 0 {
			allStartLine = startLine
		}

		lines := c.entryLines(e, maxWidth)
		if i == c.cursor {
			selFrom = len(all)
			selTo = selFrom + len(lines)
		}
		all = append(all, lines...)
	}

	skip := 0
	if c.maxHeight > 0 && len(all) > c.maxHeight {
		if allStartLine < 0 {
			allStartLine = viewStart
		}
		skip = max(viewStart-allStartLine, 0)
		end := min(skip+c.maxHeight, len(all))
		skip = min(skip, len(all))
		all = all[skip:end]
	}

	if selTo > selFrom {
		selectLines(tl[c.cursor].Kind, all, selFrom-skip, selTo-skip, maxWidth)
	}

	if total > c.maxHeight && c.maxHeight > 0 && len(all) > 0 {
		effectiveTop := viewStart
		if effectiveTop > 0 {
			all[0] = ansiDim + all[0] + ansiReset
		}
		if viewEnd < total {
			last := len(all) - 1
			all[last] = ansiDim + all[last] + ansiReset
		}
	}

	return all
}

func (c *ChatComponent) renderEntry(e *TimelineEntry, maxWidth int) []string {
	var lines []string
	contentW := max(maxWidth-4, 1)
	withMarker := func(marker string, body []string) {
		for j, l := range body {
			if j == 0 {
				lines = append(lines, margin+marker+" "+l)
			} else {
				lines = append(lines, margin+"  "+l)
			}
		}
	}

	switch e.Kind {
	case KindUser:
		text := WrapText(expandTabs(sanitizeText(e.Text)), contentW)
		for j, l := range text {
			prefix := "  "
			if j == 0 {
				prefix = tlTheme.UserMarker.Render(">") + " "
			}
			body := prefix + tlTheme.UserText.Render(l)
			lines = append(lines, margin+fillBackground(body, max(maxWidth-2, 1), tlTheme.UserBand))
		}
		for _, label := range e.Images {
			for _, l := range WrapText(label, contentW) {
				lines = append(lines, margin+"  "+tlTheme.Hint.Render(l))
			}
		}

	case KindAssistant:
		if e.md == nil {
			e.md = &mdStream{}
		}
		mdLines := e.md.Render(e.Text, contentW)
		if len(mdLines) == 0 {
			if strings.TrimSpace(e.Text) == "" {
				break
			}
			mdLines = WrapText(expandTabs(e.Text), contentW)
		}
		withMarker(tlTheme.AssistantMarker.Render(markerDot), mdLines)

	case KindThinking:
		trimmed := strings.TrimSpace(e.Text)
		if trimmed == "" {
			break
		}
		marker := tlTheme.ThinkingMarker.Render(markerThinking)
		if !e.Expanded {
			first, _, more := strings.Cut(expandTabs(trimmed), "\n")
			hint := " (enter to expand)"
			if more {
				first += " …"
			}
			summary := TruncateText(first, max(contentW-VisualWidth(hint), 1)) + hint
			withMarker(marker, []string{tlTheme.Thinking.Render(summary)})
			break
		}
		wrapped := WrapText(expandTabs(trimmed), contentW)
		for i, l := range wrapped {
			wrapped[i] = tlTheme.Thinking.Render(l)
		}
		withMarker(marker, wrapped)

	case KindTool:
		if e.ToolName == "subagent" && e.Subagent != nil {
			for _, l := range renderSubagentLine(*e.Subagent, max(maxWidth-len(margin), 1)) {
				lines = append(lines, margin+l)
			}
			break
		}
		lines = renderToolEntry(e, maxWidth)

	case KindNotice:
		noticeLines := strings.Split(e.Text, "\n")
		if contentW >= 10 {
			noticeLines = WrapText(e.Text, contentW)
		}
		for i, l := range noticeLines {
			noticeLines[i] = tlTheme.Notice.Render(l)
		}
		withMarker(tlTheme.Notice.Render(markerNotice), noticeLines)

	case KindStats:
		if e.TurnStats != nil {
			line := formatTurnStats(e.TurnStats)
			lines = append(lines, margin+"  "+tlTheme.Stats.Render(line))
		}
	}

	return lines
}

func renderToolEntry(e *TimelineEntry, maxWidth int) []string {
	indent := margin
	bodyW := max(maxWidth-len(indent)-4, 1)
	text := func(s string) string {
		if e.Status == "error" {
			return tlTheme.ErrText.Render(s)
		}
		return s
	}

	var body []string
	add := func(s string) { body = append(body, s) }
	trimmed := strings.TrimSpace(e.ToolResult)
	full := e.ToolName == "question"
	cutHint := ""
	if !e.Expanded && full {
		if trimmed != "" {
			for _, l := range wrapKeepIndent(trimmed, bodyW) {
				add(text(l))
			}
		}
	} else if !e.Expanded {
		var rows []string
		rows, cutHint = collapsedPreview(trimmed, bodyW)
		for _, l := range rows {
			add(text(l))
		}
	} else {
		if e.Text != "" {
			for _, l := range WrapText(expandTabs("args: "+e.Text), bodyW) {
				add(tlTheme.Hint.Render(l))
			}
		}
		if e.ToolResult != "" {
			add(tlTheme.Hint.Render("result:"))
			for _, l := range wrapKeepIndent(e.ToolResult, max(bodyW-2, 1)) {
				add("  " + text(l))
			}
		}
	}
	body = append(body, renderDiffLines(e.DiffPreview, bodyW)...)

	switch {
	case e.Status == "pending":
		add(tlTheme.PendingText.Render("running"))
	case e.Expanded:
		add(tlTheme.Hint.Render("enter to collapse"))
	case cutHint != "":
		add(tlTheme.Hint.Render(cutHint))
	}

	lines := []string{indent + renderToolHeader(*e, max(maxWidth-len(indent), 1))}
	for i, l := range body {
		g := gutterMid
		if i == len(body)-1 {
			g = gutterEnd
		}
		lines = append(lines, indent+"  "+tlTheme.Gutter.Render(g)+" "+l)
	}
	for i, l := range lines {
		if VisualWidth(l) > maxWidth {
			lines[i] = TruncateText(l, maxWidth)
		}
	}
	return lines
}

func renderDiffLines(diff string, width int) []string {
	if diff == "" {
		return nil
	}
	width = max(width, 1)
	var out []string
	for _, line := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
		line = ellipsize(expandTabs(line), width)
		out = append(out, tintDiffLine(diffLineMarker(line), line, width))
	}
	return out
}

func tintDiffLine(kind byte, line string, width int) string {
	switch kind {
	case '-':
		return fillBackground(tlTheme.DiffDel.Render(line), width, tlTheme.DiffDel)
	case '+':
		return fillBackground(tlTheme.DiffAdd.Render(line), width, tlTheme.DiffAdd)
	}
	rest := strings.TrimLeft(strings.TrimLeft(line, " "), "0123456789")
	n := len(line) - len(rest)
	return tlTheme.DiffLineNo.Render(line[:n]) + rest
}

func diffCounts(diff string) (add, del int) {
	for _, line := range strings.Split(diff, "\n") {
		switch diffLineMarker(line) {
		case '+':
			add++
		case '-':
			del++
		}
	}
	return add, del
}

func diffCountText(diff string) string {
	add, del := diffCounts(diff)
	return tlTheme.OKMarker.Render(fmt.Sprintf("+%d", add)) + " " + tlTheme.ErrMarker.Render(fmt.Sprintf("-%d", del))
}

func diffLineMarker(line string) byte {
	rest := strings.TrimLeft(line, " ")
	rest = strings.TrimLeft(rest, "0123456789")
	switch {
	case strings.HasPrefix(rest, "  - "), rest == "  -":
		return '-'
	case strings.HasPrefix(rest, "  + "), rest == "  +":
		return '+'
	}
	return ' '
}

func collapsedPreview(s string, width int) (rows []string, hint string) {
	if s == "" {
		return nil, ""
	}
	lines := strings.Split(s, "\n")
	earlier := max(len(lines)-maxCollapsedRows, 0)
	lines = lines[earlier:]
	var hidden []string
	if earlier > 0 {
		hidden = append(hidden, fmt.Sprintf("+%d earlier lines", earlier))
	}
	anyCut := false
	for i := len(lines) - 1; i >= 0; i-- {
		oneRowEachAbove := i
		head, cut := wrapStart(lines[i], width, maxCollapsedRows-len(rows)-oneRowEachAbove)
		rows = append(head, rows...)
		anyCut = anyCut || cut
	}
	if anyCut {
		hidden = append(hidden, "long line cut")
	}
	if len(hidden) == 0 {
		return rows, ""
	}
	hint = strings.Join(hidden, ", ") + " (enter to expand)"
	if VisualWidth(hint) > width {
		hint = "enter to expand"
	}
	return rows, hint
}

func wrapStart(line string, width, maxRows int) (rows []string, cut bool) {
	head := lineHead(line, maxRows*width)
	rows = wrapKeepIndent(head, width)
	if len(rows) <= maxRows && len(head) == len(line) {
		return rows, false
	}
	rows = rows[:min(len(rows), maxRows)]
	last := len(rows) - 1
	rows[last] = ellipsize(rows[last]+"…", width)
	return rows, true
}

func lineHead(line string, cells int) string {
	used := 0
	for rest := line; rest != ""; {
		cluster, next, w, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
		rest = next
		if cluster != " " && cluster != "\t" {
			used += w
		}
		if used > cells {
			return line[:len(line)-len(rest)]
		}
	}
	return line
}

func expandTabs(s string) string {
	const tabStop = 4
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	col := 0
	i := 0
	for i < len(s) {
		switch s[i] {
		case '\x1b':
			loc := ansiEscape.FindStringIndex(s[i:])
			if loc != nil && loc[0] == 0 {
				b.WriteString(s[i : i+loc[1]])
				i += loc[1]
				continue
			}
		case '\t':
			spaces := tabStop - (col % tabStop)
			b.WriteString(strings.Repeat(" ", spaces))
			col += spaces
			i++
			continue
		case '\n':
			b.WriteByte('\n')
			col = 0
			i++
			continue
		}
		cluster, rest, _, _ := uniseg.FirstGraphemeClusterInString(s[i:], -1)
		b.WriteString(cluster)
		col += uniseg.StringWidth(cluster)
		i += len(s[i:]) - len(rest)
	}
	return b.String()
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func formatTurnStats(s *TurnStatsData) string {
	tps := fmt.Sprintf("%.1f TPS", s.TPS)
	tokens := fmt.Sprintf("%s output, %s input", formatTokens(s.OutputTokens), formatTokens(s.InputTokens))
	if s.CacheReadTokens > 0 || s.CacheWriteTokens > 0 {
		tokens += fmt.Sprintf(" (%s cached)", formatTokens(s.CacheReadTokens+s.CacheWriteTokens))
	}
	elapsed := formatDuration(s.Elapsed)
	return tps + " | " + tokens + " | " + elapsed
}

func extractToolArg(toolName, inputJSON string) string {
	arg, fallback := rawToolArg(toolName, inputJSON)
	arg = sanitizeText(arg)
	if fallback {
		arg = shortSummary(arg)
	}
	return arg
}

func rawToolArg(toolName, inputJSON string) (arg string, fallback bool) {
	inputJSON = strings.TrimSpace(inputJSON)
	if inputJSON == "" {
		return "", false
	}

	var key string
	switch toolName {
	case "question":
		qs, err := tools.ParseQuestions(json.RawMessage(inputJSON))
		switch {
		case err != nil:
			return inputJSON, true
		case len(qs) == 1:
			return strings.Join(strings.Fields(qs[0].Question), " "), false
		}
		return fmt.Sprintf("%d questions", len(qs)), false
	case "shell":
		key = "command"
	case "read", "write", "edit":
		key = "path"
	case "subagent":
		key = "task"
	case "web_search":
		key = "query"
	case "web_fetch":
		key = "url"
	case "skill":
		key = "name"
	}

	if key != "" {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(inputJSON), &m); err == nil {
			if raw, ok := m[key]; ok {
				var val string
				if err2 := json.Unmarshal(raw, &val); err2 == nil {
					return val, false
				}
			}
		}
	}

	return inputJSON, true
}

func toolHeaderArg(e TimelineEntry) string {
	arg := extractToolArg(e.ToolName, e.Text)
	if first, _, more := strings.Cut(strings.TrimSpace(arg), "\n"); more {
		arg = first + "…"
	}
	return expandTabs(arg)
}

func renderToolHeader(e TimelineEntry, maxWidth int) string {
	arg := toolHeaderArg(e)

	var marker lipgloss.Style
	switch {
	case e.ToolName == "subagent":
		marker = tlTheme.SubagentMarker
	case e.Status == "success":
		marker = tlTheme.OKMarker
	case e.Status == "error":
		marker = tlTheme.ErrMarker
	default:
		marker = tlTheme.PendingMarker
	}

	nameStyle, argStyle := tlTheme.ToolName, tlTheme.ToolArg
	text := nameStyle.Render(e.ToolName)
	if arg != "" {
		text += " " + argStyle.Render(arg)
	}
	if e.DiffPreview != "" {
		text += " " + diffCountText(e.DiffPreview)
	}
	if e.Duration > 0 && e.Status != "pending" {
		text += tlTheme.Hint.Render(" · " + formatDuration(e.Duration))
	}
	line := marker.Render(markerDot) + " " + text
	if VisualWidth(line) > maxWidth {
		line = TruncateText(line, maxWidth)
	}
	return line
}

func wrapKeepIndent(s string, width int) []string {
	var out []string
	for _, line := range strings.Split(expandTabs(s), "\n") {
		rest := strings.TrimLeft(line, " ")
		indent := line[:len(line)-len(rest)]
		if len(indent) >= width {
			indent = ""
		}
		for _, l := range WrapText(rest, width-len(indent)) {
			out = append(out, indent+l)
		}
	}
	return out
}

const maxDisplayToolOutput = 64 * 1024

func capToolOutput(s string) string {
	if len(s) <= maxDisplayToolOutput {
		return s
	}
	half := maxDisplayToolOutput / 2
	head := half
	for head > 0 && !utf8.RuneStart(s[head]) {
		head--
	}
	tail := len(s) - half
	for tail < len(s) && !utf8.RuneStart(s[tail]) {
		tail++
	}
	return fmt.Sprintf("%s\n… %d bytes not shown …\n%s", s[:head], tail-head, s[tail:])
}
