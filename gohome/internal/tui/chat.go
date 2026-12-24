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

const maxPreviewLines = 3

// Timeline glyphs. See docs/reviews/2026-12-01-tui-timeline-redesign-design.md
// for the column layout: 2-column margin, marker, space, content.
const (
	margin         = "  "
	markerDot      = "●"
	markerThinking = "✻"
	markerNotice   = "!"
	gutterMid      = "│"
	gutterEnd      = "└"
	selMarker      = "›"
)

var tlTheme = style.DefaultTimeline()

// ChatComponent renders a timeline of entries with markdown support and scrolling.
type ChatComponent struct {
	timeline   *[]TimelineEntry
	scrollTop  int
	maxHeight  int
	autoScroll bool
	cursor     int
	lay        *chatLayout
	pending    *chatScroll // saved position, resolved by the next layout
	pendingAdj int         // scroll lines applied while pending is unresolved
}

// NewChat creates a new ChatComponent backed by the given timeline pointer.
func NewChat(timeline *[]TimelineEntry, maxHeight int) *ChatComponent {
	return &ChatComponent{
		timeline:   timeline,
		maxHeight:  maxHeight,
		autoScroll: true,
		cursor:     -1,
	}
}

// SetMaxHeight updates the visible height of the component.
func (c *ChatComponent) SetMaxHeight(h int) { c.maxHeight = h }

// SetCursor sets the index of the highlighted timeline entry.
func (c *ChatComponent) SetCursor(idx int) { c.cursor = idx }

// SetTimeline updates the timeline pointer backing this component.
func (c *ChatComponent) SetTimeline(t *[]TimelineEntry) {
	if c.timeline != t {
		c.lay = nil
	}
	c.timeline = t
}

// ScrollUp scrolls up by n lines, disabling auto-scroll.
func (c *ChatComponent) ScrollUp(n int) {
	if c.pending != nil {
		c.pendingAdj -= n
		c.autoScroll = false
		return
	}
	c.scrollTop = max(c.scrollTop-n, 0)
	c.autoScroll = false
}

// ScrollDown scrolls down by n lines and disables auto-scroll.
// Call ReEnableAutoScrollIfAtBottom afterwards to resume following new content.
func (c *ChatComponent) ScrollDown(n int) {
	if c.pending != nil {
		c.pendingAdj += n
		c.autoScroll = false
		return
	}
	c.scrollTop += n
	c.autoScroll = false
}

// ReEnableAutoScrollIfAtBottom checks whether the viewport has scrolled to the
// bottom of the content and re-enables auto-scroll if so. Call after ScrollDown
// or mouse wheel down. maxWidth is needed to compute the total line count.
func (c *ChatComponent) ReEnableAutoScrollIfAtBottom(maxWidth int) {
	if c.autoScroll || c.timeline == nil || c.maxHeight <= 0 {
		return
	}
	total := c.countLines(maxWidth)
	if total <= c.maxHeight || c.scrollTop >= total-c.maxHeight {
		c.autoScroll = true
	}
}

// ScrollToBottom re-enables auto-scroll so new content keeps the view at the bottom.
func (c *ChatComponent) ScrollToBottom() {
	c.autoScroll = true
}

// IsAutoScroll reports whether auto-scroll is active.
func (c *ChatComponent) IsAutoScroll() bool { return c.autoScroll }

// ScrollInfo returns the line position the user has reached and the total
// line count at the given width. When the cursor is active it returns the
// bottom line of the cursor entry; otherwise it returns the bottom line of
// the viewport. Used by the status bar to display scroll position.
func (c *ChatComponent) ScrollInfo(maxWidth int) (currentLine, totalLines int) {
	if c.timeline == nil || len(*c.timeline) == 0 {
		return 0, 0
	}
	totalLines = c.countLines(maxWidth)
	if totalLines <= c.maxHeight {
		return totalLines, totalLines
	}

	if c.cursor >= 0 && c.cursor < len(*c.timeline) {
		l := c.layout(maxWidth)
		pos := l.starts[c.cursor] + l.counts[c.cursor]
		return pos, totalLines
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

// DisableAutoScroll turns off auto-scroll, anchoring scrollTop to the current
// effective position so the viewport does not jump. maxWidth is the terminal
// column width used to compute the pre-expansion line count.
func (c *ChatComponent) DisableAutoScroll(maxWidth int) {
	if !c.autoScroll {
		return
	}
	// When autoScroll is true the view shows the last maxHeight lines.
	// Compute total line count so we can anchor scrollTop accordingly.
	if c.timeline == nil || len(*c.timeline) == 0 || c.maxHeight <= 0 {
		c.autoScroll = false
		return
	}
	total := c.countLines(maxWidth)
	c.scrollTop = max(total-c.maxHeight, 0)
	c.autoScroll = false
}

// EnsureCursorVisible adjusts scrollTop so the cursor entry is within the
// visible viewport. Call after changing the cursor via arrow keys.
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
		// Entry taller than viewport: pin to the top of the entry to avoid
		// oscillating between top and bottom on repeated key presses.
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

// entryLineCount returns the number of rendered lines for a single timeline entry.
func (c *ChatComponent) entryLineCount(e *TimelineEntry, maxWidth int) int {
	return len(c.entryLines(e, maxWidth))
}

// entryLines returns the cached rendered lines for e, rendering and caching
// them first if the cache is stale. Lines are rendered with a blank marker;
// Render swaps in the cursor marker at output time so cursor moves do not
// invalidate the cache.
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
	}
	return e.cachedLines
}

// sepSubagent is the separator kind of a subagent tool entry. Consecutive
// subagent lines sit together with no blank line between them.
const sepSubagent = "tool:subagent"

// sepKind returns the kind of e as the separator rule sees it.
func sepKind(e *TimelineEntry) string {
	if e.Kind == KindTool && e.ToolName == "subagent" {
		return sepSubagent
	}
	return e.Kind
}

// needsSeparator reports whether a blank line goes before an entry of
// separator kind kind (see sepKind) after one of lastVisibleKind.
func needsSeparator(kind, lastVisibleKind string) bool {
	if kind == sepSubagent && lastVisibleKind == sepSubagent {
		return false
	}
	return kind != KindStats && lastVisibleKind != KindThinking
}

// countLines returns the total number of rendered lines for all timeline
// entries at the given maxWidth, from the cached layout.
func (c *ChatComponent) countLines(maxWidth int) int {
	if c.timeline == nil {
		return 0
	}
	return c.layout(maxWidth).total
}

// Render converts the current timeline to a slice of display lines, applying
// scroll and height constraints. maxWidth is the terminal column width.
// Uses a two-pass approach: pass 1 takes the cached layout (line offsets per
// entry), which renders every entry whose cache is stale via entryLineCount;
// cached entries cost nothing. Pass 2 only assembles entries overlapping the
// visible window, reading their lines from the cache.
func (c *ChatComponent) Render(maxWidth int) []string {
	if c.timeline == nil || len(*c.timeline) == 0 {
		return nil
	}

	tl := *c.timeline

	// Pass 1: line offsets per entry come from the cached layout.
	lay := c.layout(maxWidth)
	total := lay.total

	// Determine visible window.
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

	// Pass 2: render only entries that overlap the visible window.
	var all []string
	selFrom, selTo := 0, 0 // the cursor entry's lines in all
	allStartLine := -1     // line position of all[0] in the total line space
	for i := range tl {
		e := &tl[i]
		startLine := lay.starts[i]
		entryEnd := startLine + lay.counts[i]

		// The separator line before the entry counts as part of it.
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

	// Trim to visible height by slicing precisely at the viewport boundary.
	// The rendered entries may start before viewStart (partial overlap at top)
	// or extend beyond viewEnd (partial overlap at bottom).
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

	// Style the selected entry after the trim, so only the lines that are
	// shown cost anything. all is a fresh slice, so the cache is untouched.
	if selTo > selFrom {
		selectLines(tl[c.cursor].Kind, all, selFrom-skip, selTo-skip, maxWidth)
	}

	// Apply gradient fade to boundary lines when content overflows.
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

// renderEntry produces the display lines for a single timeline entry.
func (c *ChatComponent) renderEntry(e *TimelineEntry, maxWidth int) []string {
	var lines []string
	// contentW is the width left after the margin, marker and space.
	contentW := max(maxWidth-4, 1)
	// withMarker prefixes the first line with the margin and a styled
	// marker, and indents the rest to the content column.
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
		// Live entries hold the raw typed or pasted text, so clean it here.
		text := WrapText(sanitizeText(e.Text), contentW)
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
			// Collapsed: one summary line with the first line of text.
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
		// Below 10 columns the text is not wrapped, but each line is still its
		// own entry so the count matches what is drawn.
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

// renderToolEntry renders a tool call: a header line, then a gutter with
// the output preview or full detail, any diff, and a final hint or status.
func renderToolEntry(e *TimelineEntry, maxWidth int) []string {
	indent := margin
	// bodyW is the width left after the indent, 2 columns, gutter and space.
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
	// The answers to a question are always shown in full.
	full := e.ToolName == "question"
	if !e.Expanded && full {
		if trimmed != "" {
			for _, l := range wrapKeepIndent(trimmed, bodyW) {
				add(text(l))
			}
		}
	} else if !e.Expanded {
		if pv := previewLines(e.ToolResult, maxPreviewLines); len(pv) > 0 {
			for _, pl := range pv {
				for _, wl := range wrapKeepIndent(pl, bodyW) {
					add(text(wl))
				}
			}
		} else if trimmed != "" {
			// A single-line result is shown in full instead of as a preview.
			line := TruncateText(expandTabs(trimmed), bodyW)
			add(text(line))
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

	total := len(strings.Split(trimmed, "\n"))
	switch {
	case e.Status == "pending":
		add(tlTheme.PendingText.Render("running"))
	case e.Expanded:
		add(tlTheme.Hint.Render("enter to collapse"))
	case !full && trimmed != "" && total > maxPreviewLines:
		add(tlTheme.Hint.Render(fmt.Sprintf("+%d earlier lines (enter to expand)", total-maxPreviewLines)))
	}

	lines := []string{indent + renderToolHeader(*e, max(maxWidth-len(indent), 1))}
	for i, l := range body {
		g := gutterMid
		if i == len(body)-1 {
			g = gutterEnd
		}
		lines = append(lines, indent+"  "+tlTheme.Gutter.Render(g)+" "+l)
	}
	// At very small widths the fixed columns alone can exceed the width.
	for i, l := range lines {
		if VisualWidth(l) > maxWidth {
			lines[i] = TruncateText(l, maxWidth)
		}
	}
	return lines
}

// renderDiffLines renders a diff preview as tinted lines, without gutter or
// margin. Removed and added lines get a full-width tint; context lines show
// their line number dimmed. Lines are cut to width.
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

// tintDiffLine renders a line of a diff that is already cut to width. kind is
// from diffLineMarker.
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

// diffCounts returns the number of added and removed lines in a diff preview.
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

// diffCountText is the "+2 -1" of a diff preview.
func diffCountText(diff string) string {
	add, del := diffCounts(diff)
	return tlTheme.OKMarker.Render(fmt.Sprintf("+%d", add)) + " " + tlTheme.ErrMarker.Render(fmt.Sprintf("-%d", del))
}

// diffLineMarker returns '-' or '+' for removed or added lines written by
// generateEditDiff ("<num>  - text", "<num>  + text"), and ' ' otherwise.
// Only the marker right after the line number counts, so text that contains
// "  - " on a context line is not mistaken for a removed line.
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

// previewLines returns the last maxLines lines from s for use as a dimmed
// preview below collapsed tool entries, with tabs expanded. It returns nil
// when s is empty or has one line (a single-line result is already shown in
// the arrow summary).
func previewLines(s string, maxLines int) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= 1 {
		return nil
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	for i, l := range lines {
		lines[i] = expandTabs(l)
	}
	return lines
}

// expandTabs replaces each tab with spaces to align to the next tabStop boundary.
// Columns are counted in display width (grapheme clusters), and ANSI escape
// sequences are skipped.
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

// formatDuration formats a duration for display: milliseconds if < 1s,
// otherwise seconds with one decimal place.
func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

// formatTurnStats formats a TurnStatsData into a single-line summary showing
// TPS, token counts, optional cache info, and elapsed time.
func formatTurnStats(s *TurnStatsData) string {
	tps := fmt.Sprintf("%.1f TPS", s.TPS)
	tokens := fmt.Sprintf("%s output, %s input", formatTokens(s.OutputTokens), formatTokens(s.InputTokens))
	if s.CacheReadTokens > 0 || s.CacheWriteTokens > 0 {
		tokens += fmt.Sprintf(" (%s cached)", formatTokens(s.CacheReadTokens+s.CacheWriteTokens))
	}
	elapsed := formatDuration(s.Elapsed)
	return tps + " | " + tokens + " | " + elapsed
}

// extractToolArg parses the JSON input for a tool call and returns the most
// relevant argument for display, with control characters removed. Known
// fields: "command" (shell), "path" (read/write/edit), "task" (subagent),
// "query" (web_search), "url" (web_fetch). For question it is the question, or
// how many there are. Falls back to shortSummary on
// parse failure or unknown tools.
func extractToolArg(toolName, inputJSON string) string {
	// JSON escapes such as \u001b decode to real control characters, so the
	// decoded value is sanitized.
	arg, fallback := rawToolArg(toolName, inputJSON)
	arg = sanitizeText(arg)
	if fallback {
		// Cut after sanitizing so the cut is measured on the shown text.
		arg = shortSummary(arg)
	}
	return arg
}

// rawToolArg is extractToolArg without sanitizing or cutting. Callers must
// make the result safe before display. fallback is true when the whole input
// is returned (parse failure or unknown tool); callers then shorten it with
// shortSummary after making it safe.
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

	// Fallback for unknown tools or parse failures.
	return inputJSON, true
}

// toolHeaderArg returns the main argument of a tool call as shown in its
// header: safe for display and kept to one line.
func toolHeaderArg(e TimelineEntry) string {
	arg := extractToolArg(e.ToolName, e.Text)
	// Keep the header on one line: show only the first line of the arg.
	if first, _, more := strings.Cut(strings.TrimSpace(arg), "\n"); more {
		arg = first + "…"
	}
	return expandTabs(arg)
}

// renderToolHeader builds the one-line header of a tool entry: a status
// marker, the tool name, its main argument, diff counts for edits, and the
// duration once finished. It has no margin; the caller adds it.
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
	default: // "pending" or ""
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

// wrapKeepIndent wraps like WrapText but keeps the leading whitespace of each
// line, also on its wrapped continuation lines. Tabs are expanded first. An
// indent as wide as the width is dropped so the text still fits.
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

// maxDisplayToolOutput is the most tool output kept in the timeline.
const maxDisplayToolOutput = 64 * 1024

// capToolOutput keeps the first and last half of maxDisplayToolOutput bytes
// of s, with a line between them that tells how much was left out. Shorter
// strings are returned unchanged. Cuts fall on UTF-8 boundaries.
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
