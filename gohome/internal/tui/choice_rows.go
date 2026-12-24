package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// minDescWidth is the narrowest description column. Below it, a description
// goes on its own lines under the label.
const minDescWidth = 20

// choice is a row of a menu in a panel.
type choice struct {
	label, desc string
	off         bool // cannot be picked: greyed
}

// choiceSection draws a menu with a label and a description column. In a low
// window the descriptions go.
func choiceSection(choices []choice, selected, width int) panelSection {
	labelW := 0
	for _, c := range choices {
		if c.desc != "" {
			labelW = max(labelW, VisualWidth(c.label)+3)
		}
	}
	rowW := max(width-optionLead-len(panelIndent), 1)
	var s panelSection
	for i, c := range choices {
		on := i == selected
		label, desc := lipgloss.NewStyle().Bold(on), tlTheme.Hint
		if c.off {
			label, desc = tlTheme.Gutter, tlTheme.Gutter
		}
		lead := optionLeadText(on, i+1)
		s.lines = append(s.lines, optionLines(on, lead, optionLead, choiceText(c.label, c.desc, labelW, rowW, label, desc), width)...)
		s.short = append(s.short, optionLines(on, lead, optionLead, []string{label.Render(ellipsize(c.label, rowW))}, width)...)
	}
	return s
}

// choiceText is the text of a row: the label and the description beside it,
// labelW columns from the start, or below it when there is no room.
func choiceText(label, desc string, labelW, rowW int, labelStyle, descStyle lipgloss.Style) []string {
	var row []string
	descW := rowW - labelW
	if desc == "" || descW < minDescWidth {
		for _, l := range WrapText(label, rowW) {
			row = append(row, labelStyle.Render(l))
		}
		if desc != "" {
			for _, l := range WrapText(desc, rowW) {
				row = append(row, descStyle.Render(l))
			}
		}
		return row
	}
	for i, l := range WrapText(desc, descW) {
		name := ""
		if i == 0 {
			name = label
		}
		row = append(row, labelStyle.Render(name)+strings.Repeat(" ", labelW-VisualWidth(name))+descStyle.Render(l))
	}
	return row
}

// optionLines puts the lead before the first line of a row and indents the
// others, with the selection band when the row is selected.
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

// textSection is wrapped text. In a low window it goes.
func textSection(style lipgloss.Style, width int, texts ...string) panelSection {
	s := panelSection{short: []string{}}
	for _, t := range texts {
		s.lines = append(s.lines, wrapStyled(t, width, style)...)
	}
	return s
}
