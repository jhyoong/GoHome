package tui

import (
	"slices"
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
	width = max(width, 1)
	clusters := graphemeClusters(line)
	if len(clusters) == 0 {
		return []visualRow{{logicalLine: logicalIdx, startCol: 0, runeLen: 0}}
	}

	runeAt := make([]int, len(clusters)+1)
	for i, c := range clusters {
		runeAt[i+1] = runeAt[i] + c.runes
	}

	var rows []visualRow
	for start := 0; start < len(clusters); {
		end, rowWidth, afterSpace := start, 0, start
		for end < len(clusters) && rowWidth+clusters[end].width <= width {
			rowWidth += clusters[end].width
			end++
			if clusters[end-1].space {
				afterSpace = end
			}
		}
		switch {
		case end == len(clusters):
		case afterSpace > start+1:
			end = afterSpace
		case end == start:
			end++
		}
		rows = append(rows, visualRow{logicalLine: logicalIdx, startCol: runeAt[start], runeLen: runeAt[end] - runeAt[start]})
		start = end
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
	last := 0
	for i, r := range rows {
		if r.logicalLine != logLine {
			continue
		}
		if logCol < r.startCol+r.runeLen {
			return i
		}
		last = i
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
	col := min(e.cursorCol, len(line))
	before := string(line[:col])
	after := string(line[col:])
	parts := strings.Split(cleanEditorText(before, s), "\n")

	if len(parts) == 1 {
		e.lines[e.cursorLine] = before + parts[0] + after
		e.cursorCol = e.snapToCluster(col + utf8.RuneCountInString(parts[0]))
		return
	}

	e.lines[e.cursorLine] = before + parts[0]

	last := len(parts) - 1
	endCol := utf8.RuneCountInString(parts[last])
	parts[last] += after
	e.lines = slices.Insert(e.lines, e.cursorLine+1, parts[1:]...)
	e.cursorLine += last
	e.cursorCol = e.snapToCluster(endCol)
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

	cursorRow := e.clampScroll(rows, maxH)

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
	for i, vr := range visible {
		runes := []rune(e.lines[vr.logicalLine])
		endCol := min(vr.startCol+vr.runeLen, len(runes))
		text := string(runes[vr.startCol:endCol])

		if e.scrollTop+i == cursorRow {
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

func (e *EditorComponent) clampScroll(rows []visualRow, maxH int) (cursorRow int) {
	vrIdx := findVisualRow(rows, e.cursorLine, e.cursorCol)
	if vrIdx < e.scrollTop {
		e.scrollTop = vrIdx
	}
	if vrIdx >= e.scrollTop+maxH {
		e.scrollTop = vrIdx - maxH + 1
	}
	e.scrollTop = max(min(e.scrollTop, len(rows)-maxH), 0)
	return vrIdx
}

func (e *EditorComponent) moveToRow(rows []visualRow, from, to int) {
	if e.desiredCol < 0 {
		e.desiredCol = visualColForCursor(rows, e.lines[e.cursorLine], from, e.cursorCol)
	}
	target := rows[to]
	e.cursorLine = target.logicalLine
	e.cursorCol = logColFromVisualCol(e.lines[target.logicalLine], target, e.desiredCol)
}

func (e *EditorComponent) lineLen() int { return utf8.RuneCountInString(e.lines[e.cursorLine]) }

func (e *EditorComponent) cut(from, to int) {
	if from == to {
		return
	}
	e.textChanged()
	line := []rune(e.lines[e.cursorLine])
	e.lines[e.cursorLine] = string(line[:from]) + string(line[to:])
	e.cursorCol = from
}

func (e *EditorComponent) joinNextLine() {
	e.textChanged()
	i := e.cursorLine
	e.lines = slices.Replace(e.lines, i, i+2, e.lines[i]+e.lines[i+1])
}

func (e *EditorComponent) moveVertical(dir int) {
	rows := e.buildVisualLayout(e.width)
	from := findVisualRow(rows, e.cursorLine, e.cursorCol)
	to := from + dir
	if to >= 0 && to < len(rows) {
		e.moveToRow(rows, from, to)
		return
	}
	if dir > 0 {
		e.HistoryNext()
	} else if e.history.Browsing() || e.Value() == "" {
		e.HistoryPrev()
	}
	e.desiredCol = -1
}

func (e *EditorComponent) HandleInput(msg tea.KeyPressMsg) {
	key := msg.String()
	switch key {
	case "up":
		e.moveVertical(-1)
		return
	case "down":
		e.moveVertical(1)
		return
	}

	line := e.lines[e.cursorLine]
	switch key {
	case "shift+down":
		e.InsertText("\n")
	case "left":
		if e.cursorCol > 0 {
			e.cursorCol = prevGrapheme(line, e.cursorCol)
		} else if e.cursorLine > 0 {
			e.cursorLine--
			e.cursorCol = e.lineLen()
		}
	case "right":
		if e.cursorCol < e.lineLen() {
			e.cursorCol = nextGrapheme(line, e.cursorCol)
		} else if e.cursorLine < len(e.lines)-1 {
			e.cursorLine++
			e.cursorCol = 0
		}
	case "ctrl+a", "home":
		e.cursorCol = 0
	case "ctrl+e", "end":
		e.cursorCol = e.lineLen()
	case "ctrl+k":
		e.cut(e.cursorCol, e.lineLen())
	case "ctrl+u":
		e.cut(0, e.cursorCol)
	case "backspace":
		if e.cursorCol > 0 {
			e.cut(prevGrapheme(line, e.cursorCol), e.cursorCol)
		} else if e.cursorLine > 0 {
			e.cursorLine--
			e.cursorCol = e.lineLen()
			e.joinNextLine()
		}
	case "delete":
		if e.cursorCol < e.lineLen() {
			e.cut(e.cursorCol, nextGrapheme(line, e.cursorCol))
		} else if e.cursorLine < len(e.lines)-1 {
			e.joinNextLine()
		}
	default:
		if text := typedText(msg); text != "" {
			e.InsertText(text)
		}
		return
	}
	e.desiredCol = -1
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
