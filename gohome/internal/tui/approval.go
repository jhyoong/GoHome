package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

type ApprovalReqMsg struct {
	Req   guard.ApprovalRequest
	Reply chan guard.ApprovalDecision
}

type approvalPrompt struct {
	req     guard.ApprovalRequest
	reply   chan guard.ApprovalDecision
	pattern string

	everyURL bool

	toolLabel string

	arg         string
	hasControls bool

	wrapped  []string
	wrappedW int

	preview *callPreview

	dirLine string

	selected int

	editing      bool
	patternInput textinput.Model
	patternErr   string
	patternWarn  string

	expandedSummary bool

	scroll     scrollState
	ruleScroll scrollState

	low bool

	columns int

	subagent bool

	steering   bool
	steerInput textinput.Model

	needsSudo     bool
	sudoStage     bool
	sudoOutcome   guard.ApprovalOutcome
	sudoErr       string
	passwordInput textinput.Model

	parked bool
}

const notNowKey = "Ctrl+C not now, quit"

var onOneLine = strings.NewReplacer("\n", " ", "\t", " ")

func newApprovalPrompt(req guard.ApprovalRequest, reply chan guard.ApprovalDecision) *approvalPrompt {
	pattern, warning := req.SuggestedPattern, req.PatternWarning
	if sanitizeText(pattern) != pattern {
		pattern, warning = "", ""
	}
	toolLabel, toolCtl := showControls(req.Tool)
	toolLabel = onOneLine.Replace(toolLabel)
	rawArg, fallback := rawToolArg(req.Tool, string(req.Input))
	arg, argCtl := showControls(rawArg)
	arg = expandTabs(arg)
	if fallback {
		arg = shortSummary(arg)
	}
	var dirLine string
	if req.Dir != "" {
		dir, dirCtl := showControls(req.Dir)
		dirLine = "in " + onOneLine.Replace(dir)
		argCtl = argCtl || dirCtl
	}

	preview := newCallPreview(req.Tool, req.Input, req.Dir)
	if preview != nil && preview.controls {
		argCtl = true
	}

	pi := textinput.New()
	pi.SetStyles(inputStyles())
	pi.Placeholder = "pattern"
	if req.Tool == "web_fetch" {
		pi.Placeholder = "host, or empty for every URL"
	}
	pi.SetValue(pattern)

	si := textinput.New()
	si.SetStyles(inputStyles())
	si.Placeholder = "steer message"

	pwi := textinput.New()
	pwi.SetStyles(inputStyles())
	pwi.Prompt = ""
	pwi.EchoMode = textinput.EchoPassword

	ap := &approvalPrompt{
		req:           req,
		reply:         reply,
		pattern:       pattern,
		patternWarn:   warning,
		toolLabel:     toolLabel,
		arg:           arg,
		dirLine:       dirLine,
		preview:       preview,
		hasControls:   toolCtl || argCtl,
		patternInput:  pi,
		steerInput:    si,
		needsSudo:     req.NeedsSudoPassword,
		passwordInput: pwi,
	}
	if req.PasswordOnly {
		ap.sudoStage = true
		ap.sudoOutcome = guard.AllowOnce
		ap.passwordInput.Focus()
	}
	return ap
}

func approvalTitle(ap *approvalPrompt) string {
	switch ap.req.Tool {
	case "shell":
		return "Allow this shell command?"
	case "edit":
		return "Allow this edit?"
	case "write":
		return "Allow this file write?"
	case "web_fetch":
		return "Allow this web fetch?"
	}
	return "Allow this " + ap.toolLabel + " call?"
}

func (m *Model) promptSource(sessionID string) string {
	switch sessionID {
	case m.focused:
		return ""
	case m.mainID:
		return "main"
	}
	return subagentMarks[stateRunning] + " " + m.childChipLabel(sessionID, maxSourceWidth)
}

const maxSourceWidth = 80

func (m *Model) promptStatus() string {
	if n := len(m.promptQueue); n > 0 {
		return fmt.Sprintf("+%d waiting", n)
	}
	return ""
}

func capLines(lines []string, maxLines, width int) ([]string, bool) {
	if len(lines) <= maxLines {
		return lines, false
	}
	out := append([]string(nil), lines[:maxLines]...)
	out[maxLines-1] = TruncateText(out[maxLines-1], width-4) + " ..."
	return out, true
}

func inputStyles() textinput.Styles {
	s := textinput.DefaultDarkStyles()
	s.Focused.Prompt = lipgloss.NewStyle()
	s.Blurred.Prompt = lipgloss.NewStyle()
	s.Blurred.Text = lipgloss.NewStyle()
	s.Cursor.Color = nil
	return s
}

const maxSummaryLines = 3

type ruleLayout struct {
	apart       bool
	markWarning bool
}

func renderApprovalOverlay(ap *approvalPrompt, width, maxHeight int, source, status string) string {
	ap.scroll.max, ap.ruleScroll.max = 0, 0
	out := ap.renderRule(width, maxHeight, source, status, false)
	if ap.low && ap.patternWarn != "" {
		out = ap.renderRule(width, maxHeight, source, status, true)
	}
	return out
}

func (ap *approvalPrompt) renderRule(width, maxHeight int, source, status string, markWarning bool) string {
	p := ap.panel(width, source, status, ruleLayout{markWarning: markWarning})
	if maxHeight > 0 && p.height(false) > maxHeight {
		p = ap.panel(width, source, status, ruleLayout{apart: true, markWarning: markWarning})
	}
	return p.render(width, maxHeight)
}

func (ap *approvalPrompt) panel(width int, source, status string, layout ruleLayout) panel {
	p := panel{title: approvalTitle(ap), source: source, status: status, low: &ap.low}
	p.sections = append(p.sections, summarySection(ap, width))
	p.sections = append(p.sections, infoSection(ap, width))
	if ap.preview.hasContent() {
		p.sections = append(p.sections, ap.preview.section(ap.expandedSummary, &ap.scroll, width))
	}
	switch {
	case ap.sudoStage:
		p.kind, p.title = panelSudo, "sudo needs your password"
		p.sections = append(p.sections, passwordSection(ap, width))
		p.keys = []panelKey{{"Enter run", 1}}
		if ap.req.PasswordOnly {
			p.keys = append(p.keys, panelKey{"Esc deny", 0})
		} else {
			p.keys = append(p.keys, panelKey{"Esc back", 0})
		}
		if !ap.parked && !ap.req.PasswordOnly {
			p.keys = append(p.keys, panelKey{"Ctrl+C deny", 0})
		}
	case ap.steering:
		p.sections = append(p.sections, fieldSection("Tell it what to do instead", &ap.steerInput, "", width))
		p.keys = []panelKey{{"Enter deny and send", 1}, {"Esc back", 0}}
	case ap.editing:
		label := "Allow always for commands that match this rule"
		if ap.req.Tool == "web_fetch" {
			label = "Allow always for this host, or empty for every URL"
		}
		p.sections = append(p.sections, fieldSection(label, &ap.patternInput, ap.patternErr, width))
		p.keys = []panelKey{{"Enter keep rule", 1}, {"Esc cancel", 0}}
	default:
		p.sections = append(p.sections, optionSections(ap, width, layout)...)
		p.keys = []panelKey{{"arrows choose", 3}, {"Enter confirm", 1}}
		if ap.canEditRule() {
			p.keys = append(p.keys, panelKey{"e edit rule", 2})
		}
		p.keys = append(p.keys, panelKey{"Esc deny and stop", 0})
	}
	if ap.parked && !ap.steering && !ap.editing {
		p.keys = append(p.keys, panelKey{notNowKey, 0})
	}
	return p
}

func (ap *approvalPrompt) canEditRule() bool {
	return !ap.needsSudo && (ap.req.Tool == "shell" || ap.req.Tool == "web_fetch")
}

func summarySection(ap *approvalPrompt, width int) panelSection {
	lead := panelIndent
	if ap.req.Tool == "shell" {
		lead += "$ "
	}
	textW := max(panelTextWidth(width)-len(lead)+len(panelIndent), 1)
	drawFrom := func(from int, lines []string) []string {
		out := make([]string, len(lines))
		for i, l := range lines {
			start := lead
			if from+i > 0 {
				start = strings.Repeat(" ", len(lead))
			}
			out[i] = start + tlTheme.ToolName.Render(l)
		}
		return out
	}
	draw := func(lines []string) []string { return drawFrom(0, lines) }
	key := "v"
	if ap.sudoStage {
		key = "Tab"
	}
	wrapped := ap.wrapArg(textW)
	if ap.preview != nil {
		return pathSection(ap, wrapped, draw, tlTheme.Hint.Render(panelIndent+key+" shows the full path"), width)
	}
	if ap.expandedSummary {
		return panelSection{count: len(wrapped), draw: func(from, to int) []string { return drawFrom(from, wrapped[from:to]) },
			scroll: &ap.scroll, hint: key + " show less"}
	}
	what := " shows the full call"
	if ap.req.Tool == "shell" {
		what = " shows the full command"
	}
	capped, cut := capLines(wrapped, maxSummaryLines, textW)
	s := panelSection{lines: draw(capped)}
	if cut {
		s.lines = append(s.lines, tlTheme.Hint.Render(panelIndent+key+what))
	}
	if len(wrapped) > 1 {
		hint := " · " + key + " shows all"
		first := TruncateText(wrapped[0], max(textW-VisualWidth(hint)-1, 1)) + "…"
		s.short = []string{draw([]string{first})[0] + tlTheme.Hint.Render(hint)}
	}
	return s
}

func (ap *approvalPrompt) wrapArg(width int) []string {
	if ap.wrappedW != width {
		ap.wrapped, ap.wrappedW = WrapText(ap.arg, width), width
	}
	return ap.wrapped
}

const (
	maxPathLines = 8
	minPathWidth = 12
)

func pathSection(ap *approvalPrompt, wrapped []string, draw func([]string) []string, hint string, width int) panelSection {
	textW := panelTextWidth(width)
	note := ap.preview.note
	oneLine := draw([]string{ellipsizeMiddle(ap.arg, textW)})
	if w := textW - VisualWidth(note) - 2; w >= minPathWidth {
		oneLine = addNote(draw([]string{ellipsizeMiddle(ap.arg, w)}), note, width)
	}
	lines := draw(wrapped)
	cut := draw([]string{ellipsizeMiddle(ap.arg, textW)})
	switch {
	case ap.expandedSummary && len(wrapped) > maxPathLines:
		lines = cut
	case !ap.expandedSummary && len(wrapped) > maxSummaryLines:
		lines = append(cut, hint)
	}
	return panelSection{lines: addNote(lines, note, width), short: oneLine}
}

func addNote(lines []string, note string, width int) []string {
	last := len(lines) - 1
	switch {
	case note == "":
	case VisualWidth(lines[last])+2+VisualWidth(note) <= width-len(panelIndent):
		lines[last] += "  " + note
	default:
		lines = append(lines, panelIndent+note)
	}
	return lines
}

func infoSection(ap *approvalPrompt, width int) panelSection {
	s := panelSection{tight: true, short: []string{}}
	textW := panelTextWidth(width)
	if ap.dirLine != "" {
		short := panelIndent + tlTheme.Hint.Render(ellipsizeMiddle(ap.dirLine, textW))
		if lines := wrapStyled(ap.dirLine, width, tlTheme.Hint); len(lines) <= maxSummaryLines {
			s.lines = append(s.lines, lines...)
		} else {
			s.lines = append(s.lines, short)
		}
		s.short = append(s.short, short)
	}
	if !ap.sudoStage {
		for _, l := range autoModeLines(ap.req, textW) {
			s.lines = append(s.lines, panelIndent+l)
		}
	}
	if ap.hasControls {
		warn := panelIndent + tlTheme.PanelSudo.Bold(true).Render(controlCharWarning)
		s.lines = append(s.lines, warn)
		s.short = append(s.short, warn)
	}
	return s
}

func fieldSection(label string, in *textinput.Model, errText string, width int) panelSection {
	in.SetWidth(max(panelTextWidth(width)-3, 1))
	lines := []string{panelIndent + label, panelIndent + in.View()}
	if errText != "" {
		lines = append(lines, wrapStyled("Error: "+errText, width, tlTheme.ErrText)...)
	}
	return panelSection{lines: lines}
}

func wrapStyled(text string, width int, st lipgloss.Style) []string {
	lines := WrapText(text, panelTextWidth(width))
	for i, l := range lines {
		lines[i] = panelIndent + st.Render(l)
	}
	return lines
}

const (
	autoReasonLabel = "Classifier:"
	autoErrorLabel  = "Classifier failed:"
)

var autoLabelStyle = lipgloss.NewStyle().Bold(true)

func autoModeLines(req guard.ApprovalRequest, width int) []string {
	label, text := autoReasonLabel, req.AutoReason
	if req.AutoError != "" {
		label, text = autoErrorLabel, req.AutoError
	}
	if text == "" {
		return nil
	}
	const maxAutoLines = 3
	lines, _ := capLines(WrapText(label+" "+sanitizeText(text), width), maxAutoLines, width)
	if rest, ok := strings.CutPrefix(lines[0], label); ok {
		lines[0] = autoLabelStyle.Render(label) + rest
	}
	return lines
}

func passwordSection(ap *approvalPrompt, width int) panelSection {
	const label = "Password  "
	ap.passwordInput.SetWidth(max(panelTextWidth(width)-len(label)-1, 1))
	lines := []string{panelIndent + label + ap.passwordInput.View()}
	if ap.sudoErr != "" {
		lines = append(lines, panelIndent+tlTheme.PanelSudo.Bold(true).Render(ap.sudoErr))
	}
	return panelSection{lines: lines}
}

const controlCharWarning = "Warning: this call contains control characters"

func (ap *approvalPrompt) alwaysOff() (label, reason string) {
	switch {
	case ap.req.ConfigWrite:
		return "not for this file", "not for gohome config or skill files"
	case ap.needsSudo && ap.pattern == "":
		return "not for this command", "not available for this command"
	}
	return "", ""
}
