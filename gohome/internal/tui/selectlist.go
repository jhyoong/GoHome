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
	labelLower  string
	descLower   string
}

type SelectListComponent struct {
	allItems      []SelectItem
	filtered      []SelectItem
	selected      int
	query         lineInput
	maxVisible    int
	maxH          int
	confirmDelete int
	onSelect      func(SelectItem)
	onCancel      func()
	onDelete      func(SelectItem)

	WrapDescriptions bool

	FitLabel bool
}

func initSelectItems(items []SelectItem) []SelectItem {
	for i := range items {
		items[i].labelLower = strings.ToLower(items[i].Label)
		items[i].descLower = strings.ToLower(items[i].Description)
	}
	return items
}

func NewSelectList(items []SelectItem, onSelect func(SelectItem)) *SelectListComponent {
	items = initSelectItems(items)
	sl := &SelectListComponent{
		allItems:      items,
		filtered:      append([]SelectItem{}, items...),
		maxVisible:    10,
		confirmDelete: -1,
		onSelect:      onSelect,
	}
	return sl
}

func (sl *SelectListComponent) SetMaxH(h int) { sl.maxH = h }

func (sl *SelectListComponent) Render(width int) []string {
	if sl.maxH > 0 {
		return sl.renderIn(width, sl.maxH)
	}
	var lines []string
	lines = append(lines, "> "+sl.query.view(width-2))

	if len(sl.filtered) == 0 {
		lines = append(lines, "  (no matches)")
		return lines
	}

	total := len(sl.filtered)
	vis := min(sl.maxVisible, total)
	start := max(sl.selected-vis/2, 0)
	start = min(start, total-vis)
	start = max(start, 0)
	end := start + vis

	showDesc := width > 40

	for i := start; i < end; i++ {
		item := sl.filtered[i]
		prefix := "   "
		if i == sl.selected {
			prefix = selMarker + "  "
		}

		label := ellipsize(item.Label, width-VisualWidth(prefix))
		if sl.FitLabel && showDesc && item.Description != "" {
			labelMaxW := width - VisualWidth(prefix) - 2 - VisualWidth(item.Description)
			if labelMaxW > 0 && VisualWidth(label) > labelMaxW {
				label = TruncateText(label, labelMaxW)
			}
		}
		line := prefix + label
		var extra []string

		if showDesc && item.Description != "" {
			descMaxW := width - VisualWidth(line) - 2
			if descMaxW > 0 {
				desc := item.Description
				if VisualWidth(desc) <= descMaxW || !sl.WrapDescriptions {
					if VisualWidth(desc) > descMaxW {
						desc = TruncateText(desc, descMaxW)
					}
					padding := max(width-VisualWidth(line)-VisualWidth(desc), 1)
					line = line + strings.Repeat(" ", padding) + desc
				} else {
					col := VisualWidth(line) + 2
					wrapped := WrapText(item.Description, descMaxW)
					line = line + "  " + wrapped[0]
					for _, w := range wrapped[1:] {
						extra = append(extra, strings.Repeat(" ", col)+w)
					}
				}
			}
		}

		if sl.confirmDelete == i {
			line = selectDeleteStyle.Render(TruncateText(prefix+label+"  delete? y to confirm", width))
			extra = nil
		} else if i == sl.selected {
			line = selectRow(line, width)
			for k := range extra {
				extra[k] = fillBackground(extra[k], width, tlTheme.SelectionBand)
			}
		}

		lines = append(lines, line)
		lines = append(lines, extra...)
	}

	if total > vis {
		lines = append(lines, fmt.Sprintf("  (%d/%d)", sl.selected+1, total))
	}

	return lines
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
	if sl.confirmDelete >= 0 {
		confirmed := msg.String() == "ctrl+d" || typedText(msg) == "y"
		if confirmed {
			if sl.onDelete != nil && sl.confirmDelete < len(sl.filtered) {
				sl.onDelete(sl.filtered[sl.confirmDelete])
			}
		}
		sl.confirmDelete = -1
		return nil
	}

	switch msg.String() {
	case "up":
		sl.selected--
		if sl.selected < 0 {
			sl.selected = len(sl.filtered) - 1
		}
		if sl.selected < 0 {
			sl.selected = 0
		}
	case "down":
		if len(sl.filtered) > 0 {
			sl.selected = (sl.selected + 1) % len(sl.filtered)
		}
	case "enter":
		if sl.onSelect != nil && sl.selected < len(sl.filtered) {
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
		if sl.onDelete != nil && sl.selected < len(sl.filtered) {
			sl.confirmDelete = sl.selected
		}
	default:
		sl.addQuery(typedText(msg))
	}
	return nil
}

func (sl *SelectListComponent) HandlePaste(text string) {
	if sl.confirmDelete >= 0 {
		sl.confirmDelete = -1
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
	if sl.query.buf == "" {
		sl.filtered = append([]SelectItem{}, sl.allItems...)
		sl.selected = 0
		return
	}
	q := strings.ToLower(sl.query.buf)
	var out []SelectItem
	for _, item := range sl.allItems {
		if strings.Contains(item.labelLower, q) ||
			strings.Contains(item.descLower, q) {
			out = append(out, item)
		}
	}
	sl.filtered = out
	sl.selected = 0
}

func (sl *SelectListComponent) SetItems(items []SelectItem) {
	sl.allItems = initSelectItems(items)
	sl.applyFilter()
}

func (sl *SelectListComponent) SetQuery(q string) {
	sl.query.buf = q
	sl.applyFilter()
}
