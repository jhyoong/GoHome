package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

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

type scrollState struct {
	pos, max, win int
}

func (s *scrollState) page(dir int) {
	s.pos = min(max(s.pos+dir*max(s.win-1, 1), 0), s.max)
}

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

type panelSection struct {
	lines []string
	tight bool

	draw  func(from, to int) []string
	count int

	scroll *scrollState
	hint   string
	mark   [2]int
	follow bool

	short []string
}

const minPanelWindow = 3

type panelKey struct {
	text string
	drop int
}

type panel struct {
	kind   panelKind
	title  string
	tabs   string
	source string
	status string

	sections []panelSection
	keys     []panelKey

	low *bool
}

const lowWindowText = "The window is too low to show this prompt"

const panelIndent = "  "

const panelTitleFrame = 9

func titleFits(title, status string, width int) bool {
	return VisualWidth(title)+VisualWidth(status)+panelTitleFrame <= width
}

func panelTextWidth(width int) int { return max(width-2*len(panelIndent), 1) }

func (p panel) height(blanks bool) int {
	n := 2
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
		head = nil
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

func (s *panelSection) view() []string {
	if s.draw != nil {
		return s.draw(0, s.count)
	}
	return s.lines
}

func (s *panelSection) fit(room int) {
	if s.scroll != nil && (room >= minPanelWindow || s.short == nil) {
		s.window(max(room-1, 1))
		return
	}
	if s.short != nil && len(s.short) < s.height() {
		s.lines, s.draw = s.short, nil
	}
}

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

func (p panel) titleLine(width int) string {
	st := p.kind.style()
	const edge = "━━"
	rule := func(n int) string { return st.Render(strings.Repeat("━", max(n, 0))) }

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

func stackSections(a, b panelSection) panelSection {
	n := a.height()
	rows := func(s panelSection, from, to int) []string {
		if s.draw != nil {
			return s.draw(from, to)
		}
		return s.lines[from:to]
	}
	return panelSection{count: n + b.height(), draw: func(from, to int) []string {
		var out []string
		if from < n {
			out = append(out, rows(a, from, min(to, n))...)
		}
		if to > n {
			out = append(out, rows(b, max(from, n)-n, to-n)...)
		}
		return out
	}}
}
