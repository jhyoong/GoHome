package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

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
	query         string
	maxVisible    int
	confirmDelete int
	onSelect      func(SelectItem)
	onCancel      func()
	onDelete      func(SelectItem)

	// WrapDescriptions wraps long descriptions onto extra lines instead of
	// truncating them. Off by default because windowing counts items, not lines.
	WrapDescriptions bool

	// FitLabel cuts the label instead of the description when both do not
	// fit, so short descriptions such as ages always show in full.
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

func (sl *SelectListComponent) Render(width int) []string {
	var lines []string
	lines = append(lines, "> "+sl.query+"\x1b[7m \x1b[0m")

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

		label := item.Label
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
					// Wrap under the description column.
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

// SetOnCancel sets the function called when the user presses Esc.
func (sl *SelectListComponent) SetOnCancel(fn func()) { sl.onCancel = fn }

func (sl *SelectListComponent) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	if sl.confirmDelete >= 0 {
		// y or a second Ctrl+D confirms; any other key cancels.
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
		if len(sl.query) > 0 {
			_, size := utf8.DecodeLastRuneInString(sl.query)
			sl.query = sl.query[:len(sl.query)-size]
			sl.applyFilter()
		}
	case "ctrl+d":
		if sl.onDelete != nil && sl.selected < len(sl.filtered) {
			sl.confirmDelete = sl.selected
		}
	default:
		if text := typedText(msg); text != "" {
			sl.query += text
			sl.applyFilter()
		}
	}
	return nil
}

// HandlePaste adds pasted text to the filter query, as if it were typed. Like
// any other key, a paste cancels a pending delete.
func (sl *SelectListComponent) HandlePaste(text string) {
	if sl.confirmDelete >= 0 {
		sl.confirmDelete = -1
		return
	}
	if text != "" {
		sl.query += text
		sl.applyFilter()
	}
}

func (sl *SelectListComponent) applyFilter() {
	if sl.query == "" {
		sl.filtered = append([]SelectItem{}, sl.allItems...)
		sl.selected = 0
		return
	}
	q := strings.ToLower(sl.query)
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
	sl.query = q
	sl.applyFilter()
}
