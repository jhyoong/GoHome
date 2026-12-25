package tui

import (
	"strings"
	"unicode"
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

type visualRow struct {
	logicalLine int
	startCol    int
	runeLen     int
}

type EditorComponent struct {
	lines      []string
	cursorLine int
	cursorCol  int
	scrollTop  int
	width      int
	termHeight int
	desiredCol int
	typed      bool
	history    *History
}

func NewEditor(width, termHeight int) *EditorComponent {
	return &EditorComponent{
		lines:      []string{""},
		width:      width,
		termHeight: termHeight,
		desiredCol: -1,
		history:    NewHistory(100),
	}
}

func wrapLine(line string, logicalIdx int, width int) []visualRow {
	if width < 1 {
		width = 1
	}
	clusters := graphemeClusters(line)
	if len(clusters) == 0 {
		return []visualRow{{logicalLine: logicalIdx, startCol: 0, runeLen: 0}}
	}

	var rows []visualRow
	start := 0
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

func (e *EditorComponent) buildVisualLayout(width int) []visualRow {
	wrapW := max(width-1, 1)
	var rows []visualRow
	for i, line := range e.lines {
		rows = append(rows, wrapLine(line, i, wrapW)...)
	}
	return rows
}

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
	last := 0
	for i, r := range rows {
		if r.logicalLine == logLine {
			last = i
		}
	}
	return last
}

func visualColForCursor(rows []visualRow, line string, vrIdx int, logCol int) int {
	vr := rows[vrIdx]
	localCol := max(logCol-vr.startCol, 0)
	runes := []rune(line)
	end := min(vr.startCol+localCol, len(runes))
	return uniseg.StringWidth(string(runes[vr.startCol:end]))
}

func logColFromVisualCol(line string, vr visualRow, targetVisualCol int) int {
	runes := []rune(line)
	end := min(vr.startCol+vr.runeLen, len(runes))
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

func (e *EditorComponent) SetTermHeight(h int) {
	e.termHeight = h
}

func (e *EditorComponent) maxHeight() int {
	return max(int(float64(e.termHeight)*editorMaxRatio), editorMinHeight)
}

func (e *EditorComponent) Value() string {
	return strings.Join(e.lines, "\n")
}

func cleanEditorText(before, s string) string {
	return strings.ReplaceAll(cleanInput(before, s), "\t", "    ")
}

func (e *EditorComponent) textChanged() {
	e.typed = true
	e.desiredCol = -1
	e.history.StopBrowsing()
}

func (e *EditorComponent) SetValue(s string) {
	e.history.StopBrowsing()
	e.setText(s)
}

func (e *EditorComponent) setText(s string) {
	e.desiredCol = -1
	e.typed = false
	s = cleanEditorText("", s)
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

func (e *EditorComponent) snapToCluster(col int) int {
	if col <= 0 {
		return col
	}
	return nextGrapheme(e.lines[e.cursorLine], col-1)
}

func (e *EditorComponent) InsertToken(s string) {
	line := []rune(e.lines[e.cursorLine])
	if e.cursorCol > 0 && e.cursorCol <= len(line) && !unicode.IsSpace(line[e.cursorCol-1]) {
		s = " " + s
	}
	e.InsertText(s + " ")
}

func (e *EditorComponent) InsertText(s string) {
	e.textChanged()

	line := []rune(e.lines[e.cursorLine])
	col := e.cursorCol
	if col > len(line) {
		col = len(line)
	}

	before := string(line[:col])
	after := string(line[col:])
	parts := strings.Split(cleanEditorText(before, s), "\n")

	if len(parts) == 1 {
		e.lines[e.cursorLine] = before + parts[0] + after
		e.cursorCol = e.snapToCluster(col + utf8.RuneCountInString(parts[0]))
		return
	}

	e.lines[e.cursorLine] = before + parts[0]

	newLines := make([]string, 0, len(e.lines)+len(parts)-1)
	newLines = append(newLines, e.lines[:e.cursorLine+1]...)
	newLines = append(newLines, parts[1:len(parts)-1]...)

	lastPart := parts[len(parts)-1]
	newLines = append(newLines, lastPart+after)
	newLines = append(newLines, e.lines[e.cursorLine+1:]...)

	e.lines = newLines
	e.cursorLine = e.cursorLine + len(parts) - 1
	e.cursorCol = e.snapToCluster(utf8.RuneCountInString(lastPart))
	e.clampScroll()
}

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

	end := min(e.scrollTop+maxH, totalRows)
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
		endCol := min(vr.startCol+vr.runeLen, len(runes))
		text := string(runes[vr.startCol:endCol])

		if vr.logicalLine == e.cursorLine &&
			e.cursorCol >= vr.startCol && e.cursorCol <= vr.startCol+vr.runeLen {
			localCol := e.cursorCol - vr.startCol
			out = append(out, renderCursorInRow(text, localCol))
		} else {
			out = append(out, text)
		}
	}

	for len(out)-1 < editorMinHeight {
		out = append(out, "")
	}
	out = append(out, borderLine(botIndicator))

	return out
}

func renderCursorInRow(text string, localCol int) string {
	runes := []rune(text)
	localCol = min(localCol, len(runes))

	before := string(runes[:localCol])
	if localCol < len(runes) {
		next := nextGrapheme(text, localCol)
		cell := string(runes[localCol:next])
		if uniseg.StringWidth(cell) == 0 {
			cell += " "
		}
		return before + "\x1b[7m" + cell + "\x1b[0m" + string(runes[next:])
	}
	return before + "\x1b[7m \x1b[0m"
}

func (e *EditorComponent) clampScroll() {
	rows := e.buildVisualLayout(e.width)
	e.clampScrollVisual(rows, e.maxHeight())
}

func (e *EditorComponent) clampScrollVisual(rows []visualRow, maxH int) {
	vrIdx := findVisualRow(rows, e.cursorLine, e.cursorCol)
	if vrIdx < e.scrollTop {
		e.scrollTop = vrIdx
	}
	if vrIdx >= e.scrollTop+maxH {
		e.scrollTop = vrIdx - maxH + 1
	}
	e.scrollTop = max(min(e.scrollTop, len(rows)-maxH), 0)
}

func (e *EditorComponent) moveToRow(rows []visualRow, from, to int) {
	if e.desiredCol < 0 {
		e.desiredCol = visualColForCursor(rows, e.lines[e.cursorLine], from, e.cursorCol)
	}
	target := rows[to]
	e.cursorLine = target.logicalLine
	e.cursorCol = logColFromVisualCol(e.lines[target.logicalLine], target, e.desiredCol)
	e.clampScroll()
}

func (e *EditorComponent) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "shift+down":
		e.InsertText("\n")
		return nil

	case "up":
		rows := e.buildVisualLayout(e.width)
		vrIdx := findVisualRow(rows, e.cursorLine, e.cursorCol)
		if vrIdx == 0 {
			if e.history.Browsing() || e.Value() == "" {
				e.HistoryPrev()
			}
			e.desiredCol = -1
		} else {
			e.moveToRow(rows, vrIdx, vrIdx-1)
		}
		return nil

	case "down":
		rows := e.buildVisualLayout(e.width)
		vrIdx := findVisualRow(rows, e.cursorLine, e.cursorCol)
		if vrIdx >= len(rows)-1 {
			e.HistoryNext()
			e.desiredCol = -1
		} else {
			e.moveToRow(rows, vrIdx, vrIdx+1)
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
		if line := []rune(e.lines[e.cursorLine]); e.cursorCol < len(line) {
			e.textChanged()
			e.lines[e.cursorLine] = string(line[:e.cursorCol])
		}
		return nil

	case "ctrl+u":
		e.desiredCol = -1
		if e.cursorCol > 0 {
			e.textChanged()
			line := []rune(e.lines[e.cursorLine])
			e.lines[e.cursorLine] = string(line[e.cursorCol:])
			e.cursorCol = 0
		}
		return nil

	case "backspace":
		e.desiredCol = -1
		if e.cursorCol > 0 {
			e.textChanged()
			line := []rune(e.lines[e.cursorLine])
			start := prevGrapheme(e.lines[e.cursorLine], e.cursorCol)
			e.lines[e.cursorLine] = string(line[:start]) + string(line[e.cursorCol:])
			e.cursorCol = start
		} else if e.cursorLine > 0 {
			e.textChanged()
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
			e.textChanged()
			end := nextGrapheme(e.lines[e.cursorLine], e.cursorCol)
			e.lines[e.cursorLine] = string(line[:e.cursorCol]) + string(line[end:])
		} else if e.cursorLine < len(e.lines)-1 {
			e.textChanged()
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

func (e *EditorComponent) AddHistory(text string) {
	e.history.Add(text)
	e.history.StopBrowsing()
}

func (e *EditorComponent) HistoryPrev() {
	if !e.history.Browsing() {
		e.history.StartBrowsing(e.Value())
	}
	e.setText(e.history.Prev())
}

func (e *EditorComponent) HistoryNext() {
	if e.history.Browsing() {
		e.setText(e.history.Next())
	}
}
