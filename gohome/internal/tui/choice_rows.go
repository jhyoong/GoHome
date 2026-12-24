package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

const minDescWidth = 20

type choice struct {
	label, desc string
	off         bool
}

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
		s.lines = append(s.lines, optionLines(on, lead, choiceText(c.label, c.desc, labelW, rowW, label, desc), width)...)
		s.short = append(s.short, optionLines(on, lead, []string{label.Render(ellipsize(c.label, rowW))}, width)...)
	}
	return s
}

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

func optionLines(selected bool, lead string, text []string, width int) []string {
	indent := strings.Repeat(" ", VisualWidth(lead))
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

func textSection(style lipgloss.Style, width int, text string) panelSection {
	return panelSection{lines: wrapStyled(text, width, style), short: []string{}}
}
