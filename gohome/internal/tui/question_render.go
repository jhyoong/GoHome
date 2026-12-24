package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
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

// questionLabel is questionText on one line.
func questionLabel(s string) string { return onOneLine.Replace(questionText(s)) }

// render draws the prompt. maxHeight is the most lines it may use; 0 means no
// limit. source and waiting go on the title line. When the body does not fit,
// it is a window that follows the marked row and PgUp/PgDn move.
func (q *questionPrompt) render(width, maxHeight int, source, waiting string) string {
	p := panel{kind: panelQuestion, title: "Question", source: source, status: waiting, keys: q.keys()}
	if len(q.tabs) > 1 {
		q.titleTabs(&p, width)
	}

	body := panelSection{scroll: &q.scroll, follow: q.follow}
	if t := q.tab(); t != nil {
		for _, l := range WrapText(questionText(t.q.Question), panelTextWidth(width)) {
			body.lines = append(body.lines, panelIndent+tlTheme.ToolName.Render(l))
		}
		if t.q.Multiple {
			body.lines = addNote(body.lines, tlTheme.Hint.Render("(pick any)"), width)
		}
		rows, from, to := t.renderRows(width)
		// The blank line above the rows goes when space is short: 3 lines are
		// the title, the keys and this line.
		if maxHeight <= 0 || len(body.lines)+len(rows)+3 <= maxHeight {
			body.lines = append(body.lines, "")
		}
		body.mark = [2]int{len(body.lines) + from, len(body.lines) + to}
		body.lines = append(body.lines, rows...)
	} else {
		body.lines = q.renderReview(width)
	}
	p.sections = []panelSection{body}
	return p.render(width, maxHeight)
}

// titleTabs puts the questions and the Send tab on the title line, the open
// one with a badge and the answered ones with a check mark. When that is too
// wide, the title is only the open one. The status gets its position.
func (q *questionPrompt) titleTabs(p *panel, width int) {
	names := make([]string, 0, len(q.tabs)+1)
	for _, t := range q.tabs {
		name := questionLabel(t.q.Label)
		if tools.FormatAnswer(t.answer()) != "" {
			name += " ✓"
		}
		names = append(names, name)
	}
	names = append(names, "Send")
	open := names[q.cur]
	if q.tab() != nil {
		pos := fmt.Sprintf("%d of %d", q.cur+1, len(q.tabs))
		if p.status != "" {
			pos += " · " + p.status
		}
		p.status = pos
		open = questionLabel(q.tab().q.Label)
	}

	for i, name := range names {
		if i == q.cur {
			names[i] = tlTheme.PanelBadge.Render(" " + name + " ")
		} else {
			names[i] = tlTheme.Hint.Render(name)
		}
	}
	row := strings.Join(names, "  ")
	if VisualWidth(row)+VisualWidth(p.status)+panelTitleFrame <= width {
		p.tabs = row
		return
	}
	p.title = open
}

// optionLines is the lead, the text and the selection band of the lines of one
// row. The lead is drawn on the first line only.
func optionLines(selected bool, lead string, leadW int, text []string, width int) []string {
	indent := strings.Repeat(" ", leadW)
	out := make([]string, len(text))
	for i, l := range text {
		if i == 0 {
			out[i] = lead + l
		} else {
			out[i] = indent + l
		}
		if selected {
			out[i] = fillBackground(TruncateText(out[i], width), width, tlTheme.SelectionBand)
		}
	}
	return out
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
		selected := i == t.marker
		label := lipgloss.NewStyle().Bold(selected)
		lead := t.rowLead(i)
		leadW := VisualWidth(lead)
		rowW := max(width-leadW-len(panelIndent), 1)
		var row []string
		switch {
		case i == len(labels) && t.onOwnRow():
			t.input.SetWidth(max(rowW-1, 1)) // one column for the cursor
			row = []string{TruncateText(t.input.View(), rowW)}
		case i == len(labels) && t.text() != "":
			row = []string{TruncateText(questionText(t.text()), rowW)}
		case i == len(labels):
			row = []string{tlTheme.Hint.Render(TruncateText(ownAnswerLabel, rowW))}
		default:
			desc := questionText(t.q.Options[i].Description)
			if descW := rowW - labelW; desc == "" || descW < minDescWidth {
				for _, l := range WrapText(labels[i], rowW) {
					row = append(row, label.Render(l))
				}
				if desc != "" {
					for _, l := range WrapText(desc, rowW) {
						row = append(row, tlTheme.Hint.Render(l))
					}
				}
			} else {
				for j, l := range WrapText(desc, descW) {
					name := ""
					if j == 0 {
						name = labels[i]
					}
					row = append(row, label.Render(name)+strings.Repeat(" ", labelW-VisualWidth(name))+tlTheme.Hint.Render(l))
				}
			}
		}
		if selected {
			from, to = len(lines), len(lines)+len(row)
		}
		// A question without options has only a text field: no band.
		lines = append(lines, optionLines(selected && len(t.q.Options) > 0, lead, leadW, row, width)...)
	}
	return lines, from, to
}

// rowLead is the marker, the number and, when several may be picked, the
// check box of row i.
func (t *questionTab) rowLead(i int) string {
	if len(t.q.Options) == 0 {
		return panelIndent + tlTheme.PanelQuestion.Render(">") + " "
	}
	lead := optionLeadText(i == t.marker, i+1)
	if !t.q.Multiple {
		return lead
	}
	if (i < len(t.chosen) && t.chosen[i]) || (i == len(t.chosen) && t.text() != "") {
		return lead + "[" + tlTheme.PanelQuestion.Render("x") + "] "
	}
	return lead + "[ ] "
}

// renderReview lists the answers for the Send tab.
func (q *questionPrompt) renderReview(width int) []string {
	labels := make([]string, len(q.tabs))
	labelW := 0
	for i, t := range q.tabs {
		labels[i] = TruncateText(questionLabel(t.q.Label), max(width/3, 1))
		labelW = max(labelW, VisualWidth(labels[i]))
	}
	var lines []string
	for i, t := range q.tabs {
		style := lipgloss.NewStyle()
		answer := questionText(tools.FormatAnswer(t.answer()))
		if answer == "" {
			answer, style = "no answer: the model decides", tlTheme.Hint
		}
		label := labels[i]
		for _, l := range WrapText(answer, max(panelTextWidth(width)-labelW-2, 1)) {
			lines = append(lines, panelIndent+tlTheme.Hint.Render(label)+strings.Repeat(" ", labelW-VisualWidth(label)+2)+style.Render(l))
			label = ""
		}
	}
	return lines
}

// keys names the keys of the open tab. How to leave always stays.
func (q *questionPrompt) keys() []panelKey {
	const dropEnter, dropToggle, dropArrows, dropTabs = 1, 2, 3, 4
	stop := "Esc stop the run"
	if q.subagent {
		stop = "Esc stop the subagent"
	}
	var keys []panelKey
	add := func(text string, drop int) { keys = append(keys, panelKey{text, drop}) }

	t := q.tab()
	enter := "Enter next"
	if len(q.tabs) == 1 {
		enter = "Enter answer"
	}
	switch {
	case t == nil:
		add("Enter send answers", dropEnter)
		add("Tab change", dropTabs)
	case t.onOwnRow():
		add(enter, dropEnter)
		if len(t.q.Options) > 0 {
			add("↑↓ back to the choices", dropArrows)
		}
	case t.q.Multiple:
		add("Space toggle", dropToggle)
		add(enter, dropEnter)
	default:
		add("↑↓ choose", dropArrows)
		add(enter, dropEnter)
	}
	if t != nil && len(q.tabs) > 1 {
		add("Tab switch question", dropTabs)
	}
	add(stop, 0)
	if q.parked {
		add(notNowKey, 0)
	}
	return keys
}
