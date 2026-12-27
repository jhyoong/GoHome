package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var selectDeleteStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

type SelectItem struct {
	Value       string
	Label       string
	Description string
}

type SelectListComponent struct {
	allItems      []SelectItem
	filtered      []SelectItem
	selected      int
	query         lineInput
	maxVisible    int
	maxH          int
	confirmDelete bool
	onSelect      func(SelectItem)
	onCancel      func()
	onDelete      func(SelectItem)

	WrapDescriptions bool

	FitLabel bool
}

func NewSelectList(items []SelectItem, onSelect func(SelectItem)) *SelectListComponent {
	return &SelectListComponent{allItems: items, filtered: items, maxVisible: 10, onSelect: onSelect}
}

func (sl *SelectListComponent) SetMaxH(h int) { sl.maxH = h }

func (sl *SelectListComponent) Render(width int) []string {
	if sl.maxH > 0 {
		return sl.renderIn(width, sl.maxH)
	}
	lines := []string{"> " + sl.query.view(width-2)}
	total := len(sl.filtered)
	if total == 0 {
		return append(lines, "  (no matches)")
	}
	vis := min(sl.maxVisible, total)
	start := min(max(sl.selected-vis/2, 0), total-vis)
	for i := start; i < start+vis; i++ {
		lines = append(lines, sl.row(i, width)...)
	}
	if total > vis {
		lines = append(lines, fmt.Sprintf("  (%d/%d)", sl.selected+1, total))
	}
	return lines
}

func (sl *SelectListComponent) row(i, width int) []string {
	item, prefix := sl.filtered[i], "   "
	if i == sl.selected {
		prefix = selMarker + "  "
	}
	desc := item.Description
	if width <= 40 {
		desc = ""
	}
	line := prefix + ellipsize(item.Label, width-VisualWidth(prefix))
	if room := width - 2 - VisualWidth(desc); sl.FitLabel && desc != "" && room > VisualWidth(prefix) {
		line = TruncateText(line, room)
	}
	if i == sl.selected && sl.confirmDelete {
		return []string{selectDeleteStyle.Render(TruncateText(line+"  delete? y to confirm", width))}
	}

	rows := []string{line}
	if col := VisualWidth(line) + 2; desc != "" && col < width {
		if sl.WrapDescriptions && VisualWidth(desc) > width-col {
			rows = nil
			for k, l := range WrapText(desc, width-col) {
				if k > 0 {
					line = strings.Repeat(" ", col-2)
				}
				rows = append(rows, line+"  "+l)
			}
		} else {
			desc = TruncateText(desc, width-col)
			rows[0] += strings.Repeat(" ", max(width-col+2-VisualWidth(desc), 1)) + desc
		}
	}
	if i == sl.selected {
		for k, r := range rows {
			rows[k] = selectRow(r, width)
		}
	}
	return rows
}

func (sl *SelectListComponent) renderIn(width, room int) []string {
	low := *sl
	low.WrapDescriptions, low.maxH = false, 0
	var lines []string
	for from := range 2 {
		rows := min(sl.maxVisible, max(len(sl.filtered), 1))
		for low.maxVisible = rows; low.maxVisible >= min(rows, 2-from); low.maxVisible-- {
			lines = low.Render(width)[from:]
			if len(lines) <= room {
				return lines
			}
		}
	}
	return lines[:max(room, 0)]
}

func (sl *SelectListComponent) SetOnCancel(fn func()) { sl.onCancel = fn }

func (sl *SelectListComponent) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	if sl.confirmDelete {
		sl.confirmDelete = false
		if msg.String() == "ctrl+d" || typedText(msg) == "y" {
			sl.onDelete(sl.filtered[sl.selected])
		}
		return nil
	}

	n := len(sl.filtered)
	switch msg.String() {
	case "up":
		sl.selected = (sl.selected + n - 1) % max(n, 1)
	case "down":
		sl.selected = (sl.selected + 1) % max(n, 1)
	case "enter":
		if sl.onSelect != nil && n > 0 {
			sl.onSelect(sl.filtered[sl.selected])
		}
	case "esc":
		if sl.onCancel != nil {
			sl.onCancel()
		}
	case "backspace":
		if sl.query.buf != "" {
			sl.query.backspace()
			sl.applyFilter()
		}
	case "ctrl+d":
		sl.confirmDelete = sl.onDelete != nil && n > 0
	default:
		sl.addQuery(typedText(msg))
	}
	return nil
}

func (sl *SelectListComponent) HandlePaste(text string) {
	if sl.confirmDelete {
		sl.confirmDelete = false
		return
	}
	sl.addQuery(text)
}

func (sl *SelectListComponent) addQuery(text string) {
	before := sl.query.buf
	if sl.query.add(text); sl.query.buf != before {
		sl.applyFilter()
	}
}

func (sl *SelectListComponent) applyFilter() {
	q := strings.ToLower(sl.query.buf)
	sl.filtered, sl.selected = nil, 0
	for _, item := range sl.allItems {
		if strings.Contains(strings.ToLower(item.Label), q) || strings.Contains(strings.ToLower(item.Description), q) {
			sl.filtered = append(sl.filtered, item)
		}
	}
}

func (sl *SelectListComponent) SetItems(items []SelectItem) {
	sl.allItems = items
	sl.applyFilter()
}

func (sl *SelectListComponent) SetQuery(q string) {
	sl.query.buf = q
	sl.applyFilter()
}
