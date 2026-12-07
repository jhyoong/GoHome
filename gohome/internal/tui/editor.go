package tui

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/rivo/uniseg"
)

const (
	editorMinHeight = 3
	editorMaxRatio  = 0.3
)

var editorBorder = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

// visualRow represents one screen line produced by soft-wrapping a logical line.
type visualRow struct {
	logicalLine int // index into EditorComponent.lines
	startCol    int // rune offset where this visual row begins
	runeLen     int // number of runes in this visual row
}

// EditorComponent is a multi-line text editor implementing Interactive.
type EditorComponent struct {
	lines      []string
	cursorLine int
	cursorCol  int
	scrollTop  int
	width      int
	termHeight int
	desiredCol int // sticky visual column for Up/Down; -1 means unset
	history    *History
	browsing   bool
}

// NewEditor creates a new EditorComponent with the given dimensions.
func NewEditor(width, termHeight int) *EditorComponent {
	return &EditorComponent{
		lines:      []string{""},
		width:      width,
		termHeight: termHeight,
		desiredCol: -1,
		history:    NewHistory(100),
	}
}

// wrapLine splits a single logical line into visual rows that fit within width
// terminal columns. It wraps at word boundaries (spaces) when possible, falling
// back to character-boundary breaks for words wider than width. Uses
// uniseg.StringWidth for correct wide-character handling.
func wrapLine(line string, logicalIdx int, width int) []visualRow {
	if width < 1 {
		width = 1
	}
	clusters := graphemeClusters(line)
	if len(clusters) == 0 {
		return []visualRow{{logicalLine: logicalIdx, startCol: 0, runeLen: 0}}
	}

	var rows []visualRow
	start := 0 // cluster index
	// runeAt[i] is the rune offset where cluster i starts.
	runeAt := make([]int, len(clusters)+1)
	for i, c := range clusters {
		runeAt[i+1] = runeAt[i] + c.runes
	}

	for start < len(clusters) {
		visualW := 0
		end := start
		lastSpace := -1

		for end < len(clusters) {
			c := clusters[end]
			if visualW+c.width > width {
				break
			}
			if c.space {
				lastSpace = end
			}
			visualW += c.width
			end++
		}

		if end == len(clusters) {
			rows = append(rows, visualRow{logicalLine: logicalIdx, startCol: runeAt[start], runeLen: runeAt[end] - runeAt[start]})
			break
		}

		if lastSpace > start {
			breakAt := lastSpace + 1
			rows = append(rows, visualRow{logicalLine: logicalIdx, startCol: runeAt[start], runeLen: runeAt[breakAt] - runeAt[start]})
			start = breakAt
		} else {
			if end == start {
				end = start + 1
			}
			rows = append(rows, visualRow{logicalLine: logicalIdx, startCol: runeAt[start], runeLen: runeAt[end] - runeAt[start]})
			start = end
		}
	}

	return rows
}

// buildVisualLayout wraps all logical lines and returns the full visual row list.
func (e *EditorComponent) buildVisualLayout(width int) []visualRow {
	wrapW := width - 1
	if wrapW < 1 {
		wrapW = 1
	}
	var rows []visualRow
	for i, line := range e.lines {
		rows = append(rows, wrapLine(line, i, wrapW)...)
	}
	return rows
}

// findVisualRow returns the visual row index containing the cursor position.
func findVisualRow(rows []visualRow, logLine, logCol int) int {
	for i, r := range rows {
		if r.logicalLine != logLine {
			continue
		}
		if logCol >= r.startCol && logCol < r.startCol+r.runeLen {
			return i
		}
		if r.runeLen == 0 && logCol == r.startCol {
			return i
		}
	}
	// Cursor is at end of line -- return the last visual row for this logical line.
	last := 0
	for i, r := range rows {
		if r.logicalLine == logLine {
			last = i
		}
	}
	return last
}

// visualColForCursor returns the visual column of the cursor within its visual row.
func visualColForCursor(rows []visualRow, line string, vrIdx int, logCol int) int {
	vr := rows[vrIdx]
	localCol := logCol - vr.startCol
	if localCol < 0 {
		localCol = 0
	}
	runes := []rune(line)
	end := vr.startCol + localCol
	if end > len(runes) {
		end = len(runes)
	}
	return uniseg.StringWidth(string(runes[vr.startCol:end]))
}

// logColFromVisualCol maps a visual column width back to a rune offset within
// a visual row, used when moving the cursor vertically between rows.
func logColFromVisualCol(line string, vr visualRow, targetVisualCol int) int {
	runes := []rune(line)
	end := vr.startCol + vr.runeLen
	if end > len(runes) {
		end = len(runes)
	}
	w := 0
	pos := vr.startCol
	for _, c := range graphemeClusters(string(runes[vr.startCol:end])) {
		if w+c.width > targetVisualCol {
			return pos
		}
		w += c.width
		pos += c.runes
	}
	return end
}

// SetTermHeight updates the terminal height (for resize events).
func (e *EditorComponent) SetTermHeight(h int) {
	e.termHeight = h
}

// maxHeight returns the maximum number of content lines to display.
func (e *EditorComponent) maxHeight() int {
	h := int(float64(e.termHeight) * editorMaxRatio)
	if h < editorMinHeight {
		h = editorMinHeight
	}
	return h
}

// Value returns the editor content as a single string with newlines.
func (e *EditorComponent) Value() string {
	return strings.Join(e.lines, "\n")
}

// SetValue sets the editor content, splitting on newlines, and moves the
// cursor to the end of the last line.
func (e *EditorComponent) SetValue(s string) {
	if s == "" {
		e.lines = []string{""}
		e.cursorLine = 0
		e.cursorCol = 0
		e.scrollTop = 0
		return
	}
	e.lines = strings.Split(s, "\n")
	e.cursorLine = len(e.lines) - 1
	e.cursorCol = utf8.RuneCountInString(e.lines[e.cursorLine])
	e.clampScroll()
}

// InsertRune inserts a rune at the current cursor position.
func (e *EditorComponent) InsertRune(r rune) {
	e.desiredCol = -1
	if e.browsing {
		e.history.StopBrowsing()
		e.browsing = false
	}
	line := []rune(e.lines[e.cursorLine])
	col := e.cursorCol
	if col > len(line) {
		col = len(line)
	}
	newLine := make([]rune, 0, len(line)+1)
	newLine = append(newLine, line[:col]...)
	newLine = append(newLine, r)
	newLine = append(newLine, line[col:]...)
	e.lines[e.cursorLine] = string(newLine)
	e.cursorCol = e.snapToCluster(col + 1)
}

// snapToCluster moves col to the end of the grapheme cluster that contains
// it on the cursor line, so an insert never leaves the cursor inside a cluster.
func (e *EditorComponent) snapToCluster(col int) int {
	if col <= 0 {
		return col
	}
	return nextGrapheme(e.lines[e.cursorLine], col-1)
}

// InsertNewline splits the current line at the cursor position.
func (e *EditorComponent) InsertNewline() {
	e.desiredCol = -1
	if e.browsing {
		e.history.StopBrowsing()
		e.browsing = false
	}
	line := []rune(e.lines[e.cursorLine])
	col := e.cursorCol
	if col > len(line) {
		col = len(line)
	}
	before := string(line[:col])
	after := string(line[col:])
	e.lines[e.cursorLine] = before
	// Insert the new line after current.
	newLines := make([]string, 0, len(e.lines)+1)
	newLines = append(newLines, e.lines[:e.cursorLine+1]...)
	newLines = append(newLines, after)
	newLines = append(newLines, e.lines[e.cursorLine+1:]...)
	e.lines = newLines
	e.cursorLine++
	e.cursorCol = 0
	e.clampScroll()
}

// InsertText inserts a block of text at the current cursor position.
// It strips carriage returns, replaces tabs with four spaces, and splits on
// newlines so multi-line pastes are handled correctly.
func (e *EditorComponent) InsertText(s string) {
	e.desiredCol = -1
	if e.browsing {
		e.history.StopBrowsing()
		e.browsing = false
	}

	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\t", "    ")

	parts := strings.Split(s, "\n")
	if len(parts) == 0 {
		return
	}

	line := []rune(e.lines[e.cursorLine])
	col := e.cursorCol
	if col > len(line) {
		col = len(line)
	}

	before := string(line[:col])
	after := string(line[col:])

	if len(parts) == 1 {
		e.lines[e.cursorLine] = before + parts[0] + after
		e.cursorCol = e.snapToCluster(col + utf8.RuneCountInString(parts[0]))
		return
	}

	// First part appends to current line's prefix.
	e.lines[e.cursorLine] = before + parts[0]

	// Middle parts are new lines.
	newLines := make([]string, 0, len(e.lines)+len(parts)-1)
	newLines = append(newLines, e.lines[:e.cursorLine+1]...)
	newLines = append(newLines, parts[1:len(parts)-1]...)

	// Last part gets the suffix from the original line.
	lastPart := parts[len(parts)-1]
	newLines = append(newLines, lastPart+after)
	newLines = append(newLines, e.lines[e.cursorLine+1:]...)

	e.lines = newLines
	e.cursorLine = e.cursorLine + len(parts) - 1
	e.cursorCol = e.snapToCluster(utf8.RuneCountInString(lastPart))
	e.clampScroll()
}

// Render returns terminal lines for the editor at the given width.
// It includes a top border, content lines (scrolled), and a bottom border.
func (e *EditorComponent) Render(width int) []string {
	e.width = width
	maxH := e.maxHeight()

	borderLine := func(indicator string) string {
		base := strings.Repeat("─", max(width-len(indicator), 1))
		return editorBorder.Render(base + indicator)
	}

	rows := e.buildVisualLayout(width)
	totalRows := len(rows)

	e.clampScrollVisual(rows, maxH)

	end := e.scrollTop + maxH
	if end > totalRows {
		end = totalRows
	}
	visible := rows[e.scrollTop:end]

	topIndicator := ""
	if e.scrollTop > 0 {
		topIndicator = "^"
	}

	botIndicator := ""
	if end < totalRows {
		botIndicator = "v"
	}

	out := []string{borderLine(topIndicator)}
	for _, vr := range visible {
		runes := []rune(e.lines[vr.logicalLine])
		endCol := vr.startCol + vr.runeLen
		if endCol > len(runes) {
			endCol = len(runes)
		}
		text := string(runes[vr.startCol:endCol])

		if vr.logicalLine == e.cursorLine &&
			e.cursorCol >= vr.startCol && e.cursorCol <= vr.startCol+vr.runeLen {
			localCol := e.cursorCol - vr.startCol
			out = append(out, renderCursorInRow(text, localCol))
		} else {
			out = append(out, sanitizeText(text))
		}
	}

	for len(out)-1 < editorMinHeight {
		out = append(out, "")
	}
	out = append(out, borderLine(botIndicator))

	return out
}

// renderCursorInRow inserts reverse-video styling at localCol within a visual
// row's text. Control characters are removed for display only; the editor
// value keeps them. A cursor on a removed character is shown as a space.
func renderCursorInRow(text string, localCol int) string {
	runes := []rune(text)
	if localCol > len(runes) {
		localCol = len(runes)
	}

	before := sanitizeText(string(runes[:localCol]))
	if localCol < len(runes) {
		next := nextGrapheme(text, localCol)
		cursorChar := sanitizeText(string(runes[localCol:next]))
		if cursorChar == "" {
			cursorChar = " "
		}
		after := sanitizeText(string(runes[next:]))
		return before + "\x1b[7m" + cursorChar + "\x1b[0m" + after
	}
	return before + "\x1b[7m \x1b[0m"
}

// clampScroll is a legacy helper for callers that don't have the visual layout.
// It builds the layout and delegates to clampScrollVisual.
func (e *EditorComponent) clampScroll() {
	rows := e.buildVisualLayout(e.width)
	e.clampScrollVisual(rows, e.maxHeight())
}

// clampScrollVisual ensures scrollTop keeps the cursor's visual row visible.
func (e *EditorComponent) clampScrollVisual(rows []visualRow, maxH int) {
	vrIdx := findVisualRow(rows, e.cursorLine, e.cursorCol)
	if vrIdx < e.scrollTop {
		e.scrollTop = vrIdx
	}
	if vrIdx >= e.scrollTop+maxH {
		e.scrollTop = vrIdx - maxH + 1
	}
	if e.scrollTop < 0 {
		e.scrollTop = 0
	}
}

// HandleInput handles keyboard input and returns a tea.Cmd.
func (e *EditorComponent) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "shift+down":
		e.InsertNewline()
		return nil

	case "up":
		rows := e.buildVisualLayout(e.width)
		vrIdx := findVisualRow(rows, e.cursorLine, e.cursorCol)
		if vrIdx == 0 {
			// History opens only from an empty editor or while browsing, so a
			// draft keeps its cursor.
			if e.browsing || e.Value() == "" {
				if !e.browsing {
					e.history.StartBrowsing(e.Value())
					e.browsing = true
				}
				e.SetValue(e.history.Prev())
			}
			e.desiredCol = -1
		} else {
			if e.desiredCol < 0 {
				e.desiredCol = visualColForCursor(rows, e.lines[e.cursorLine], vrIdx, e.cursorCol)
			}
			target := rows[vrIdx-1]
			e.cursorLine = target.logicalLine
			e.cursorCol = logColFromVisualCol(e.lines[target.logicalLine], target, e.desiredCol)
			e.clampScroll()
		}
		return nil

	case "down":
		rows := e.buildVisualLayout(e.width)
		vrIdx := findVisualRow(rows, e.cursorLine, e.cursorCol)
		if vrIdx >= len(rows)-1 {
			if e.browsing {
				next := e.history.Next()
				e.SetValue(next)
				if !e.history.Browsing() {
					e.browsing = false
				}
			}
			e.desiredCol = -1
		} else {
			if e.desiredCol < 0 {
				e.desiredCol = visualColForCursor(rows, e.lines[e.cursorLine], vrIdx, e.cursorCol)
			}
			target := rows[vrIdx+1]
			e.cursorLine = target.logicalLine
			e.cursorCol = logColFromVisualCol(e.lines[target.logicalLine], target, e.desiredCol)
			e.clampScroll()
		}
		return nil

	case "left":
		e.desiredCol = -1
		if e.cursorCol > 0 {
			e.cursorCol = prevGrapheme(e.lines[e.cursorLine], e.cursorCol)
		} else if e.cursorLine > 0 {
			e.cursorLine--
			e.cursorCol = utf8.RuneCountInString(e.lines[e.cursorLine])
			e.clampScroll()
		}
		return nil

	case "right":
		e.desiredCol = -1
		lineLen := utf8.RuneCountInString(e.lines[e.cursorLine])
		if e.cursorCol < lineLen {
			e.cursorCol = nextGrapheme(e.lines[e.cursorLine], e.cursorCol)
		} else if e.cursorLine < len(e.lines)-1 {
			e.cursorLine++
			e.cursorCol = 0
			e.clampScroll()
		}
		return nil

	case "ctrl+a", "home":
		e.desiredCol = -1
		e.cursorCol = 0
		return nil

	case "ctrl+e", "end":
		e.desiredCol = -1
		e.cursorCol = utf8.RuneCountInString(e.lines[e.cursorLine])
		return nil

	case "ctrl+k":
		e.desiredCol = -1
		line := []rune(e.lines[e.cursorLine])
		e.lines[e.cursorLine] = string(line[:e.cursorCol])
		return nil

	case "ctrl+u":
		e.desiredCol = -1
		line := []rune(e.lines[e.cursorLine])
		e.lines[e.cursorLine] = string(line[e.cursorCol:])
		e.cursorCol = 0
		return nil

	case "backspace":
		e.desiredCol = -1
		if e.cursorCol > 0 {
			line := []rune(e.lines[e.cursorLine])
			start := prevGrapheme(e.lines[e.cursorLine], e.cursorCol)
			newLine := make([]rune, 0, len(line))
			newLine = append(newLine, line[:start]...)
			newLine = append(newLine, line[e.cursorCol:]...)
			e.lines[e.cursorLine] = string(newLine)
			e.cursorCol = start
		} else if e.cursorLine > 0 {
			// Join with previous line.
			prev := e.lines[e.cursorLine-1]
			cur := e.lines[e.cursorLine]
			newCol := utf8.RuneCountInString(prev)
			e.lines = append(e.lines[:e.cursorLine-1], append([]string{prev + cur}, e.lines[e.cursorLine+1:]...)...)
			e.cursorLine--
			e.cursorCol = newCol
			e.clampScroll()
		}
		return nil

	case "delete":
		e.desiredCol = -1
		line := []rune(e.lines[e.cursorLine])
		if e.cursorCol < len(line) {
			end := nextGrapheme(e.lines[e.cursorLine], e.cursorCol)
			newLine := make([]rune, 0, len(line))
			newLine = append(newLine, line[:e.cursorCol]...)
			newLine = append(newLine, line[end:]...)
			e.lines[e.cursorLine] = string(newLine)
		} else if e.cursorLine < len(e.lines)-1 {
			// Join with next line.
			cur := e.lines[e.cursorLine]
			next := e.lines[e.cursorLine+1]
			e.lines = append(e.lines[:e.cursorLine], append([]string{cur + next}, e.lines[e.cursorLine+2:]...)...)
		}
		return nil

	}

	if text := typedText(msg); text != "" {
		e.InsertText(text)
	}
	return nil
}

// HandlePaste inserts pasted text at the cursor. Every line is kept.
func (e *EditorComponent) HandlePaste(text string) {
	// Some terminals separate pasted lines with a bare CR.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	e.InsertText(text)
}

// AddHistory records submitted text for Up recall and ends any browsing.
func (e *EditorComponent) AddHistory(text string) {
	e.history.Add(text)
	e.browsing = false
}

// HistoryPrev recalls the previous submitted text. The first call saves the
// current draft so HistoryNext can restore it.
func (e *EditorComponent) HistoryPrev() {
	if !e.browsing {
		e.history.StartBrowsing(e.Value())
		e.browsing = true
	}
	e.SetValue(e.history.Prev())
}

// HistoryNext moves towards newer entries; past the newest it restores the draft.
func (e *EditorComponent) HistoryNext() {
	if e.browsing {
		e.SetValue(e.history.Next())
	}
}
