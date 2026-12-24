package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const ownAnswerLabel = "Type your own answer"

// minDescWidth is the narrowest description column. Below it, a description
// goes on its own lines under the option.
const minDescWidth = 20

// questionText makes text from the model safe to show.
func questionText(s string) string {
	s, _ = showControls(s)
	return expandTabs(s)
}

// render draws the prompt box. maxHeight is the most lines it may use; 0
// means no limit. When the body does not fit, it is a window that follows
// the marked row and PgUp/PgDn move; the tab row and key line always show.
func (q *questionPrompt) render(width, maxHeight int, focusedSessionID string) string {
	boxW := approvalBoxWidth(width)
	contentW := boxW - approvalBoxStyle.GetHorizontalPadding()

	var body []string
	from, to := 0, 0 // body lines of the marked row
	if t := q.tab(); t != nil {
		title := questionText(t.q.Question)
		if t.q.Multiple {
			title += " (pick any)"
		}
		if q.req.SessionID != focusedSessionID {
			title = "[" + q.req.SessionID + "] " + title
		}
		body = append(WrapText(title, contentW), "")
		rows, mFrom, mTo := t.renderRows(contentW)
		from, to = len(body)+mFrom, len(body)+mTo
		body = append(body, rows...)
	} else {
		body = q.renderReview(contentW)
	}

	var head []string
	if len(q.tabs) > 1 {
		head = append(head, q.tabRow(contentW), "")
	}
	tail := []string{"", q.keyLine(contentW)}

	q.scrollMax = 0
	border := approvalBoxStyle.GetVerticalBorderSize()
	if maxHeight > 0 && border+len(head)+len(body)+len(tail) > maxHeight {
		// Too tall: drop the blank lines around the body first.
		head, tail = head[:min(len(head), 1)], tail[1:]
	}
	if maxHeight > 0 && border+len(head)+len(body)+len(tail) > maxHeight {
		// Still too tall: show a window, with one line for the position.
		win := max(maxHeight-border-len(head)-len(tail)-1, 1)
		q.scrollMax, q.scrollWin = max(len(body)-win, 0), win
		if q.follow {
			q.scroll = max(q.scroll, to-win)
			q.scroll = min(q.scroll, from)
		}
		q.scroll = min(max(q.scroll, 0), q.scrollMax)
		end := min(q.scroll+win, len(body))
		pos := fmt.Sprintf("(lines %d-%d of %d, PgUp/PgDn to scroll)", q.scroll+1, end, len(body))
		body = append(slices.Clone(body[q.scroll:end]), TruncateText(pos, contentW))
	}

	inner := strings.Join(slices.Concat(head, body, tail), "\n")
	// Style.Width includes the border.
	return approvalBoxStyle.Width(boxW + approvalBoxStyle.GetHorizontalBorderSize()).Render(inner)
}

// tabRow shows the questions and the Send tab, the open one in brackets and
// the answered ones with a check mark. When that is too wide, it shows only
// the open one and its position.
func (q *questionPrompt) tabRow(width int) string {
	var names []string
	for i, t := range q.tabs {
		name := questionText(t.q.Label)
		switch {
		case i == q.cur:
			name = "[" + name + "]"
		case tools.FormatAnswer(t.answer()) != "":
			name += " ✓"
		}
		names = append(names, name)
	}
	send := "Send"
	if q.tab() == nil {
		send = "[Send]"
	}
	row := strings.Join(append(names, send), " │ ")
	if VisualWidth(row) <= width {
		return row
	}
	if t := q.tab(); t != nil {
		send = fmt.Sprintf("%d of %d: %s", q.cur+1, len(q.tabs), questionText(t.q.Label))
	}
	return TruncateText(send, width)
}

// renderRows draws the option rows and the row for the own answer. from and
// to are the lines of the marked row.
func (t *questionTab) renderRows(width int) (lines []string, from, to int) {
	labels := make([]string, len(t.q.Options))
	labelW := 0
	for i, o := range t.q.Options {
		labels[i] = questionText(o.Label)
		labelW = max(labelW, VisualWidth(labels[i]))
		if t.chosen[i] && !t.q.Multiple {
			labels[i] += " ✓"
		}
	}
	if !t.q.Multiple {
		labelW += 2 // room for the check mark
	}
	labelW += 2

	for i := range len(labels) + 1 {
		prefix := t.rowPrefix(i)
		indent := strings.Repeat(" ", len(prefix))
		rowW := width - len(prefix)
		var row []string
		switch {
		case i == len(labels) && t.onOwnRow():
			t.input.SetWidth(max(rowW-1, 1)) // one column for the cursor
			row = []string{TruncateText(t.input.View(), rowW)}
		case i == len(labels):
			text := ownAnswerLabel
			if t.text() != "" {
				text = questionText(t.text())
			}
			row = []string{TruncateText(text, rowW)}
		default:
			desc := questionText(t.q.Options[i].Description)
			if descW := rowW - labelW; desc == "" || descW < minDescWidth {
				row = WrapText(labels[i], rowW)
				if desc != "" {
					row = append(row, WrapText(desc, rowW)...)
				}
			} else {
				row = WrapText(desc, descW)
				for j := range row {
					label := ""
					if j == 0 {
						label = labels[i]
					}
					row[j] = label + strings.Repeat(" ", labelW-VisualWidth(label)) + row[j]
				}
			}
		}
		if i == t.marker {
			from, to = len(lines), len(lines)+len(row)
		}
		for j, l := range row {
			if j == 0 {
				l = prefix + l
			} else {
				l = indent + l
			}
			lines = append(lines, l)
		}
	}
	return lines, from, to
}

// rowPrefix is the marker, the number and, when several may be picked, the
// check box of row i.
func (t *questionTab) rowPrefix(i int) string {
	marker := "  "
	if i == t.marker {
		marker = "> "
	}
	if len(t.q.Options) == 0 {
		return marker
	}
	if !t.q.Multiple {
		return fmt.Sprintf("%s[%d] ", marker, i+1)
	}
	box := "[ ]"
	if (i < len(t.chosen) && t.chosen[i]) || (i == len(t.chosen) && t.text() != "") {
		box = "[x]"
	}
	return fmt.Sprintf("%s%s %d ", marker, box, i+1)
}

// renderReview lists the answers for the Send tab.
func (q *questionPrompt) renderReview(width int) []string {
	labels := make([]string, len(q.tabs))
	labelW := 0
	for i, t := range q.tabs {
		labels[i] = TruncateText(questionText(t.q.Label), max(width/3, 1))
		labelW = max(labelW, VisualWidth(labels[i]))
	}
	var lines []string
	for i, t := range q.tabs {
		answer := questionText(tools.FormatAnswer(t.answer()))
		if answer == "" {
			answer = "(no answer: the model decides)"
		}
		label := labels[i]
		for _, l := range WrapText(answer, max(width-labelW-4, 1)) {
			lines = append(lines, "  "+label+strings.Repeat(" ", labelW-VisualWidth(label)+2)+l)
			label = ""
		}
	}
	return lines
}

// keyLine names the keys of the open tab. Entries are dropped when they do
// not fit, the least needed first; how to leave always stays.
func (q *questionPrompt) keyLine(width int) string {
	stop := "Esc: stop the run"
	if q.subagent {
		stop = "Esc: stop the subagent"
	}
	if q.parked {
		stop += " | " + notNowKey
	}
	var toggle, enter, arrows, tabs string
	if len(q.tabs) > 1 {
		tabs = "Tab/Shift+Tab: move"
	}
	if t := q.tab(); t == nil {
		enter, tabs = "Enter: send answers", "Tab/Shift+Tab: change"
	} else {
		enter = "Enter: next"
		if len(q.tabs) == 1 {
			enter = "Enter: answer"
		}
		if t.q.Multiple && !t.onOwnRow() {
			toggle = "Space: toggle"
		}
		if t.onOwnRow() && len(t.q.Options) > 0 {
			arrows = "Up/Down: back to the choices"
		}
	}
	for _, drop := range []*string{nil, &tabs, &arrows, &toggle, &enter} {
		if drop != nil {
			*drop = ""
		}
		parts := slices.DeleteFunc([]string{toggle, enter, arrows, tabs, stop}, func(s string) bool { return s == "" })
		if line := strings.Join(parts, " | "); VisualWidth(line) <= width {
			return line
		}
	}
	return TruncateText(stop, width)
}
