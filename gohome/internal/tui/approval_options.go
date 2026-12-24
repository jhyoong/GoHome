package tui

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// Widths of the approval options in two columns. The Deny column is as wide as
// its longest option.
const (
	minTwoColumnWidth = 70
	optionLead        = 6 // " › 1  "
	optionGap         = 3
	maxAllowColumn    = 38
	denyColumn        = optionLead + len(denySteerText)
)

const (
	alwaysText       = "always  "
	allowAlwaysText  = "Allow always  "
	denySteerText    = "and tell it what to do instead"
	denyContinueText = "and let it try another way"
)

// maxRuleLines is how many lines a rule may take beside its option. A longer
// one gets a section of its own, which can scroll.
const maxRuleLines = 3

// ruleText is what Allow always saves, in words or as the pattern itself. off
// is set when no rule can be saved.
func (ap *approvalPrompt) ruleText() (text string, off bool) {
	switch {
	case ap.req.ConfigWrite:
		return "not for this file", true
	case ap.needsSudo && ap.pattern == "":
		return "not for this command", true
	case ap.req.Tool == "web_fetch" && ap.pattern == "":
		return "every web_fetch call", false
	case ap.req.Tool != "shell" && ap.req.Tool != "web_fetch":
		return "every " + ap.toolLabel + " call", false
	case ap.pattern == "":
		return "no rule yet", false
	}
	text, _ = showControls(ap.pattern)
	return strings.NewReplacer("\n", `\n`, "\t", `\t`).Replace(text), false
}

// allowColumn is the width of the Allow column in a window of width columns.
func allowColumn(width int) int { return min(width-denyColumn-optionGap, maxAllowColumn) }

// approvalColumns is 2 when the options fit side by side with the whole rule,
// and 1 otherwise. A rule is never cut: the user must see what is saved.
func approvalColumns(ap *approvalPrompt, width int) int {
	rule, _ := ap.ruleText()
	if width < minTwoColumnWidth || VisualWidth(rule) > allowColumn(width)-optionLead-len(alwaysText) {
		return 1
	}
	return 2
}

// moveColumn moves the selection to the other column.
func (ap *approvalPrompt) moveColumn(right bool) {
	if ap.columns != 2 {
		return
	}
	switch {
	case right && ap.selected < 2:
		ap.selected += 2
	case !right && ap.selected >= 2:
		ap.selected = min(ap.selected-2, 1)
	}
}

// optionSections draws the five options, with the errors and warnings for the
// rule. A rule that is too long for its option goes first, on its own, and so
// does one of more than one line with ruleApart.
func optionSections(ap *approvalPrompt, width int, ruleApart bool) []panelSection {
	rule, off := ap.ruleText()
	ap.columns = approvalColumns(ap, width)
	ruleLines := []string{rule}
	var out []panelSection
	if ap.columns == 1 {
		ruleLines = HardWrapText(rule, max(width-optionLead-len(allowAlwaysText)-1, 1))
	}
	if len(ruleLines) > maxRuleLines || (ruleApart && len(ruleLines) > 1) {
		out = append(out, ruleSection(ap, rule, width))
		rule = "a long rule"
		ruleLines = []string{rule}
		if width >= minTwoColumnWidth {
			ap.columns = 2
		}
	}
	ruleStyle := tlTheme.PanelApproval
	if off {
		ruleStyle = tlTheme.Gutter
	}
	stop := "and stop the run"
	if ap.subagent {
		stop = "and stop the subagent"
	}
	always := func(label string) string {
		if off {
			return tlTheme.Gutter.Render(label)
		}
		return label
	}

	var lines []string
	if ap.columns == 2 {
		left := allowColumn(width)
		allow := []string{
			ap.option(0, "once", left),
			ap.option(1, always(alwaysText)+ruleStyle.Render(rule), left),
			strings.Repeat(" ", left),
		}
		deny := []string{
			ap.option(2, stop, denyColumn),
			ap.option(3, denySteerText, denyColumn),
			ap.option(4, denyContinueText, denyColumn),
		}
		gap := strings.Repeat(" ", optionGap)
		head := padRight(panelIndent+tlTheme.PanelApproval.Bold(true).Render("Allow"), left) + gap +
			panelIndent + tlTheme.PanelSudo.Bold(true).Render("Deny")
		lines = append(lines, head)
		for i := range allow {
			lines = append(lines, allow[i]+gap+deny[i])
		}
	} else {
		lines = append(lines, ap.option(0, "Allow once", width))
		indent := strings.Repeat(" ", optionLead+len(allowAlwaysText))
		for i, l := range ruleLines {
			if i == 0 {
				lines = append(lines, ap.option(1, always(allowAlwaysText)+ruleStyle.Render(l), width))
				continue
			}
			l = indent + ruleStyle.Render(l)
			if ap.selected == 1 {
				l = fillBackground(l, width, tlTheme.SelectionBand)
			}
			lines = append(lines, l)
		}
		lines = append(lines,
			ap.option(2, "Deny "+stop, width),
			ap.option(3, "Deny "+denySteerText, width),
			ap.option(4, "Deny "+denyContinueText, width))
	}

	if ap.patternWarn != "" && ap.pattern != "" {
		lines = append(lines, wrapStyled("Warning: "+sanitizeText(ap.patternWarn), width, tlTheme.Notice)...)
	}
	if ap.patternErr != "" {
		lines = append(lines, wrapStyled("Error: "+ap.patternErr, width, tlTheme.ErrText)...)
	}
	return append(out, panelSection{lines: lines})
}

// ruleSection shows a whole rule. In a low window it is one line, cut.
func ruleSection(ap *approvalPrompt, rule string, width int) panelSection {
	const label = "Rule: "
	textW := panelTextWidth(width)
	s := panelSection{
		lines:  []string{panelIndent + "Rule for Allow always"},
		scroll: &ap.ruleScroll,
		short:  []string{panelIndent + label + tlTheme.PanelApproval.Render(ellipsize(rule, max(textW-len(label), 1)))},
	}
	for _, l := range HardWrapText(rule, textW) {
		s.lines = append(s.lines, panelIndent+tlTheme.PanelApproval.Render(l))
	}
	return s
}

// option is the row of menu item i, width columns wide.
func (ap *approvalPrompt) option(i int, text string, width int) string {
	return optionRow(i == ap.selected, i+1, text, width)
}

// optionRow is a numbered row of a panel. The selected one has the marker and
// the selection band.
func optionRow(selected bool, n int, text string, width int) string {
	if !selected {
		return padRight(optionLeadText(false, n)+text, width)
	}
	row := optionLeadText(true, n) + lipgloss.NewStyle().Bold(true).Render(text)
	return fillBackground(TruncateText(row, width), width, tlTheme.SelectionBand)
}

// optionLeadText is the marker and the number of a row, optionLead columns wide.
func optionLeadText(selected bool, n int) string {
	if selected {
		return " " + tlTheme.SelectionMarker.Render(fmt.Sprintf("%s %d", selMarker, n)) + "  "
	}
	return "   " + tlTheme.Hint.Render(strconv.Itoa(n)) + "  "
}

// padRight pads or cuts s to width columns.
func padRight(s string, width int) string {
	s = TruncateText(s, width)
	return s + strings.Repeat(" ", max(width-VisualWidth(s), 0))
}
