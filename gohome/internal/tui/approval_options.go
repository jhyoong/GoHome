package tui

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	minTwoColumnWidth = 70
	optionLead        = 6
	optionGap         = 3
	maxAllowColumn    = 38
	denyColumn        = optionLead + len(denySteerText)
)

const (
	optAllowOnce = iota
	optAllowAlways
	optDenyStop
	optDenySteer
	optDenyContinue
	approvalOptions
)

const (
	alwaysText       = "always  "
	allowAlwaysText  = "Allow always  "
	riskyAlwaysText  = "Always, risky "
	riskyRuleText    = "a risky rule"
	denySteerText    = "and tell it what to do instead"
	denyContinueText = "and let it try another way"
)

const maxRuleLines = 3

func (ap *approvalPrompt) ruleText() (text string, off bool) {
	if label, _ := ap.alwaysOff(); label != "" {
		return label, true
	}
	switch {
	case ap.everyURL:
		return "every web_fetch call", false
	case ap.req.Tool != "shell" && ap.req.Tool != "web_fetch":
		return "every " + ap.toolLabel + " call", false
	case ap.pattern == "":
		return "no rule yet", false
	}
	return promptLine(ap.pattern), false
}

func allowColumn(width int) int { return min(width-denyColumn-optionGap, maxAllowColumn) }

func approvalColumns(ap *approvalPrompt, width int) int {
	rule, _ := ap.ruleText()
	if width < minTwoColumnWidth || VisualWidth(rule) > allowColumn(width)-optionLead-len(alwaysText) {
		return 1
	}
	return 2
}

func (ap *approvalPrompt) moveColumn(right bool) {
	if ap.columns != 2 {
		return
	}
	switch {
	case right && ap.selected < optDenyStop:
		ap.selected += optDenyStop
	case !right && ap.selected >= optDenyStop:
		ap.selected = min(ap.selected-optDenyStop, optAllowAlways)
	}
}

func optionSections(ap *approvalPrompt, width int, layout ruleLayout) []panelSection {
	rule, off := ap.ruleText()
	ap.columns = approvalColumns(ap, width)
	ruleLines := []string{rule}
	var out []panelSection
	if ap.columns == 1 {
		ruleLines = HardWrapText(rule, max(width-optionLead-len(allowAlwaysText)-1, 1))
	}
	if len(ruleLines) > maxRuleLines || (layout.apart && len(ruleLines) > 1) {
		out = append(out, ruleSection(ap, rule, width))
		rule = "a long rule"
		ruleLines = []string{rule}
		if width >= minTwoColumnWidth {
			ap.columns = 2
		}
	}
	labelStyle, ruleStyle := lipgloss.NewStyle(), tlTheme.PanelApproval
	if off {
		labelStyle, ruleStyle = tlTheme.Gutter, tlTheme.Gutter
	}
	stop := "and stop the run"
	if ap.subagent {
		stop = "and stop the subagent"
	}

	var lines []string
	if ap.columns == 2 {
		left := allowColumn(width)
		mark := ""
		if layout.markWarning {
			mark = strings.Repeat(" ", optionLead) + tlTheme.Notice.Render(riskyRuleText)
		}
		allow := []string{
			ap.option(optAllowOnce, "once", left),
			ap.option(optAllowAlways, labelStyle.Render(alwaysText)+ruleStyle.Render(rule), left),
			padRight(mark, left),
		}
		deny := []string{
			ap.option(optDenyStop, stop, denyColumn),
			ap.option(optDenySteer, denySteerText, denyColumn),
			ap.option(optDenyContinue, denyContinueText, denyColumn),
		}
		gap := strings.Repeat(" ", optionGap)
		head := padRight(panelIndent+tlTheme.PanelApproval.Bold(true).Render("Allow"), left) + gap +
			panelIndent + tlTheme.PanelSudo.Bold(true).Render("Deny")
		lines = append(lines, head)
		for i := range allow {
			lines = append(lines, allow[i]+gap+deny[i])
		}
	} else {
		always := allowAlwaysText
		if layout.markWarning {
			always = riskyAlwaysText
		}
		for i, l := range ruleLines {
			label := strings.Repeat(" ", len(allowAlwaysText))
			if i == 0 {
				label = labelStyle.Render(always)
			}
			ruleLines[i] = label + ruleStyle.Render(l)
		}
		lines = append(lines, ap.option(optAllowOnce, "Allow once", width))
		lines = append(lines, ap.optionLines(optAllowAlways, ruleLines, width)...)
		lines = append(lines,
			ap.option(optDenyStop, "Deny "+stop, width),
			ap.option(optDenySteer, "Deny "+denySteerText, width),
			ap.option(optDenyContinue, "Deny "+denyContinueText, width))
	}

	if ap.patternWarn != "" && !layout.markWarning {
		lines = append(lines, wrapStyled("Warning: "+sanitizeText(ap.patternWarn), width, tlTheme.Notice)...)
	}
	if ap.patternErr != "" {
		lines = append(lines, wrapStyled("Error: "+ap.patternErr, width, tlTheme.ErrText)...)
	}
	return append(out, panelSection{lines: lines})
}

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

func (ap *approvalPrompt) option(i int, text string, width int) string {
	return padRight(ap.optionLines(i, []string{text}, width)[0], width)
}

func (ap *approvalPrompt) optionLines(i int, text []string, width int) []string {
	on := i == ap.selected
	text[0] = lipgloss.NewStyle().Bold(on).Render(text[0])
	return optionLines(on, optionLeadText(on, i+1), text, width)
}

func optionLeadText(selected bool, n int) string {
	if selected {
		return " " + tlTheme.SelectionMarker.Render(fmt.Sprintf("%s %d", selMarker, n)) + "  "
	}
	return "   " + tlTheme.Hint.Render(strconv.Itoa(n)) + "  "
}

func padRight(s string, width int) string {
	s = TruncateText(s, width)
	return s + strings.Repeat(" ", max(width-VisualWidth(s), 0))
}
