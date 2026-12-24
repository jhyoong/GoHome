package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

// panelKind sets the colour of a panel's title line.
type panelKind int

const (
	panelApproval panelKind = iota
	panelSudo
	panelQuestion
	panelInfo
)

func (k panelKind) style() lipgloss.Style {
	switch k {
	case panelSudo:
		return tlTheme.PanelSudo
	case panelQuestion:
		return tlTheme.PanelQuestion
	case panelInfo:
		return tlTheme.PanelInfo
	}
	return tlTheme.PanelApproval
}

// scrollState is the position of a section that can be taller than its room.
// max and win are set at render time; max 0 means everything fits.
type scrollState struct {
	pos, max, win int
}

// page moves the window one page up (dir -1) or down (dir 1).
func (s *scrollState) page(dir int) {
	s.pos = min(max(s.pos+dir*max(s.win-1, 1), 0), s.max)
}

// handleKey moves the window on PgUp and PgDown, when there is one. It reports
// whether it did.
func (s *scrollState) handleKey(key string) bool {
	if s.max == 0 {
		return false
	}
	switch key {
	case "pgup":
		s.page(-1)
	case "pgdown":
		s.page(1)
	default:
		return false
	}
	return true
}

// panelSection is a block of rendered lines. Blank lines separate sections.
type panelSection struct {
	lines []string
	tight bool // no blank line above

	// draw renders the lines from up to to, for a section with many lines
	// (count). It is used in place of lines.
	draw  func(from, to int) []string
	count int

	// scroll is set for a section that becomes a window when it does not fit.
	// hint is added to its position line. With follow, the lines mark[0] to
	// mark[1] are kept in view.
	scroll *scrollState
	hint   string
	mark   [2]int
	follow bool

	// short replaces the lines when they do not fit and fewer than
	// minPanelWindow lines are left.
	short []string
}

// minPanelWindow is the lowest window that is worth scrolling: two lines and
// the position.
const minPanelWindow = 3

// panelKey is one part of the key line. Parts with a higher drop go first
// when the line is too long; those with 0 stay.
type panelKey struct {
	text string
	drop int
}

// panel is the area above the status bar that asks the user something: a
// title line, sections and a key line. Texts must be safe to show.
type panel struct {
	kind   panelKind
	title  string
	tabs   string // styled; replaces the title
	source string // who asks, on the right of the title; cut first
	status string // right of source; whole, or not there

	sections []panelSection
	keys     []panelKey

	// low tells the caller whether the window is too low for all that must be
	// seen. The panel then says so, and the caller takes no answer. Without
	// it, the end of the panel shows.
	low *bool
}

// lowWindowText replaces a prompt that does not fit.
const lowWindowText = "The window is too low to show this prompt"

// panelIndent is the left margin of text in a panel. Selected rows start at
// the edge.
const panelIndent = "  "

// panelTitleFrame is what the title line needs besides the title and the text
// on the right: "━━ title ━ text ━━".
const panelTitleFrame = 9

// titleFits reports whether a title line of width columns has room for title
// and status, both whole.
func titleFits(title, status string, width int) bool {
	return VisualWidth(title)+VisualWidth(status)+panelTitleFrame <= width
}

// panelTextWidth is the room for text between the margins of a panel.
func panelTextWidth(width int) int { return max(width-2*len(panelIndent), 1) }

// height is the number of lines of the whole panel.
func (p panel) height(blanks bool) int {
	n := 2 // the title and the key line
	if blanks && len(p.sections) > 0 {
		n++
	}
	for i, s := range p.sections {
		n += s.height()
		if blanks && i > 0 && !s.tight {
			n++
		}
	}
	return n
}

// render returns the panel, width columns wide. maxHeight is the most lines it
// may use; 0 means no limit. When it is too tall, it gives up the blank lines
// first, then the lines of its sections, the later sections first.
func (p panel) render(width, maxHeight int) string {
	width = max(width, 1)
	p.sections = slices.Clone(p.sections)
	for _, s := range p.sections {
		if s.scroll != nil {
			s.scroll.max = 0
		}
	}
	if p.low != nil {
		*p.low = false
	}
	blanks := maxHeight <= 0 || p.height(true) <= maxHeight
	if !blanks {
		for i := len(p.sections) - 1; i >= 0; i-- {
			if over := p.height(false) - maxHeight; over > 0 {
				p.sections[i].fit(p.sections[i].height() - over)
			}
		}
	}

	var body []string
	for i, s := range p.sections {
		if blanks && i > 0 && !s.tight {
			body = append(body, "")
		}
		body = append(body, s.view()...)
	}
	if blanks && len(p.sections) > 0 {
		body = append(body, "")
	}
	body = append(body, tlTheme.Hint.Render(panelIndent+fitKeys(p.keys, panelTextWidth(width))))
	head := []string{p.titleLine(width)}
	if maxHeight > 0 && len(body)+1 > maxHeight {
		head = nil // the call and the options matter more than the title
	}
	if maxHeight > 0 && len(body) > maxHeight {
		if p.low != nil {
			*p.low = true
			keys := slices.DeleteFunc(slices.Clone(p.keys), func(k panelKey) bool { return k.drop > 0 })
			body = []string{panelIndent + tlTheme.Notice.Render(lowWindowText),
				tlTheme.Hint.Render(panelIndent + fitKeys(keys, panelTextWidth(width)))}
		}
		body = body[max(len(body)-maxHeight, 0):]
	}
	for i, l := range body {
		body[i] = fillBackground(TruncateText(l, width), width, tlTheme.PanelBand)
	}
	return strings.Join(append(head, body...), "\n")
}

func (s *panelSection) height() int {
	if s.draw != nil {
		return s.count
	}
	return len(s.lines)
}

// view returns the rendered lines.
func (s *panelSection) view() []string {
	if s.draw != nil {
		return s.draw(0, s.count)
	}
	return s.lines
}

// fit makes the section room lines high, or as near as it can get: as a
// window, or with its short form.
func (s *panelSection) fit(room int) {
	if s.scroll != nil && (room >= minPanelWindow || s.short == nil) {
		s.window(max(room-1, 1))
		return
	}
	if s.short != nil && len(s.short) < s.height() {
		s.lines, s.draw = s.short, nil
	}
}

// window cuts the section to win lines and adds a line with the position.
func (s *panelSection) window(win int) {
	total := s.height()
	if total <= win {
		return
	}
	sc := s.scroll
	sc.max, sc.win = total-win, win
	if s.follow {
		sc.pos = max(sc.pos, s.mark[1]-win)
		sc.pos = min(sc.pos, s.mark[0])
	}
	sc.pos = min(max(sc.pos, 0), sc.max)
	pos := fmt.Sprintf("lines %d-%d of %d · PgUp/PgDn scroll", sc.pos+1, sc.pos+win, total)
	if s.hint != "" {
		pos += " · " + s.hint
	}
	if s.draw != nil {
		s.lines, s.draw = s.draw(sc.pos, sc.pos+win), nil
	} else {
		s.lines = slices.Clone(s.lines[sc.pos : sc.pos+win])
	}
	s.lines = append(s.lines, tlTheme.Hint.Render(panelIndent+pos))
}

// titleLine is the rule with the title on the left, and the source and the
// status on the right. The source gives way first, then the status.
func (p panel) titleLine(width int) string {
	st := p.kind.style()
	const edge = "━━"
	rule := func(n int) string { return st.Render(strings.Repeat("━", max(n, 0))) }

	// "━━ title ━" is the least; the right side adds " text ━━".
	title := p.tabs
	if title == "" {
		title = st.Bold(true).Render(ellipsize(p.title, max(width-6, 1)))
	}
	room := width - VisualWidth(title) - panelTitleFrame
	source, status := p.source, p.status
	if VisualWidth(status) > room {
		status = ""
	}
	if source != "" {
		left := room
		if status != "" {
			left -= VisualWidth(status) + 3
		}
		if source = ellipsize(source, max(left, 0)); left < 4 {
			source = ""
		}
	}
	right := source
	if status != "" {
		if right != "" {
			right += " · "
		}
		right += status
	}

	line := st.Render(edge) + " " + title + " "
	if right == "" {
		return TruncateText(line+rule(width-VisualWidth(line)), width)
	}
	end := " " + tlTheme.Hint.Render(right) + " " + st.Render(edge)
	return line + rule(width-VisualWidth(line)-VisualWidth(end)) + end
}

// fitKeys joins the key parts that fit in width columns.
func fitKeys(keys []panelKey, width int) string {
	keys = slices.Clone(keys)
	for {
		texts := make([]string, len(keys))
		worst := 0
		for i, k := range keys {
			texts[i] = k.text
			if k.drop > keys[worst].drop {
				worst = i
			}
		}
		line := strings.Join(texts, " · ")
		if VisualWidth(line) <= width || len(keys) == 0 || keys[worst].drop == 0 {
			return TruncateText(line, width)
		}
		keys = slices.Delete(keys, worst, worst+1)
	}
}
