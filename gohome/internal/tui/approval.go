package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

// ApprovalReqMsg is sent by Frontend.RequestApproval into the Bubble Tea loop.
// It is exported so that tests can send it directly via tm.Send.
// The reply channel must be buffered (cap >= 1) so resolving never blocks Update.
type ApprovalReqMsg struct {
	Req   guard.ApprovalRequest
	Reply chan guard.ApprovalDecision
}

// approvalPrompt holds all UI state for one pending approval request.
type approvalPrompt struct {
	req     guard.ApprovalRequest
	reply   chan guard.ApprovalDecision
	pattern string // current (possibly edited) pattern

	// toolLabel is req.Tool with control characters shown as text, for
	// display. req.Tool keeps the raw value for comparisons.
	toolLabel string

	// arg is the tool argument (e.g. the shell command) with control
	// characters shown as text. hasControls is true when the tool name or
	// argument held any; the prompt then shows controlCharWarning.
	arg         string
	hasControls bool

	// wrapped holds arg wrapped to wrappedW columns.
	wrapped  []string
	wrappedW int

	// preview is the change of an edit or write call, else nil.
	preview *callPreview

	// dirLine is "in <folder>" when the call runs outside the project
	// folder (req.Dir is set), and "" otherwise.
	dirLine string

	// selected is the currently highlighted menu item (0=Allow once, 1=Allow always,
	// 2=Deny and stop, 3=Deny and steer, 4=Deny and continue). Zero-init gives
	// us "Allow once" as the default.
	selected int

	// edit sub-mode: user pressed 'e' to edit the pattern
	editing      bool
	patternInput textinput.Model
	patternErr   string // validation error shown while editing
	patternWarn  string // ValidatePattern warning for the current pattern

	// expandedSummary: user pressed 'v' (menu) or Tab (password dialog) to
	// see the full summary
	expandedSummary bool

	// scroll is the position in the expanded summary, ruleScroll in a rule
	// that is too long for the options.
	scroll     scrollState
	ruleScroll scrollState

	// low is set when the last frame had no room for the prompt: only Esc and
	// Ctrl+C answer it then.
	low bool

	// columns is how many columns the options were last drawn in.
	columns int

	subagent bool // asked by a subagent, so Deny and stop ends only that one

	// steer sub-mode: user pressed '4' to deny and steer
	steering   bool
	steerInput textinput.Model

	// sudo password sub-mode: command needs sudo password.
	// sudoStage is set after the user picks Allow; while set, every key goes
	// to passwordInput. sudoOutcome remembers which Allow option was picked.
	needsSudo     bool
	sudoStage     bool
	sudoOutcome   guard.ApprovalOutcome
	sudoErr       string
	passwordInput textinput.Model

	// parked is set for the call the resumed session waited at. Ctrl+C leaves
	// it parked and quits.
	parked bool
}

// notNowKey names Ctrl+C at the prompt of a parked call.
const notNowKey = "Ctrl+C not now, quit"

// onOneLine replaces the line breaks and tabs that showControls keeps.
var onOneLine = strings.NewReplacer("\n", " ", "\t", " ")

// newApprovalPrompt builds an approvalPrompt from a request.
func newApprovalPrompt(req guard.ApprovalRequest, reply chan guard.ApprovalDecision) *approvalPrompt {
	// The suggested pattern comes from the command text. A pattern with
	// control characters is not offered: removing them could also remove
	// escaping backslashes and widen the rule.
	pattern := req.SuggestedPattern
	if sanitizeText(pattern) != pattern {
		pattern = ""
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
	// Whitelisted sudo commands skip the menu and open the password stage.
	if req.PasswordOnly {
		ap.sudoStage = true
		ap.sudoOutcome = guard.AllowOnce
		ap.passwordInput.Focus()
	}
	return ap
}

// approvalTitle is the question on the title line.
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

// promptSource names the session that asks, for the title line of a prompt:
// the task of a subagent, or "main". It is empty for the focused session.
func (m *Model) promptSource(sessionID string) string {
	switch sessionID {
	case m.focused:
		return ""
	case m.mainID:
		return "main"
	}
	return subagentMarks[stateRunning] + " " + m.childChipLabel(sessionID, maxSourceWidth)
}

// maxSourceWidth caps the task on the title line, before the width of the
// window does.
const maxSourceWidth = 80

// promptStatus says how many prompts wait behind the open one.
func (m *Model) promptStatus() string {
	if n := len(m.promptQueue); n > 0 {
		return fmt.Sprintf("+%d waiting", n)
	}
	return ""
}

// capLines keeps at most maxLines lines. When lines are dropped, the last kept
// line is trimmed so that it plus " ..." fits within width columns.
func capLines(lines []string, maxLines, width int) ([]string, bool) {
	if len(lines) <= maxLines {
		return lines, false
	}
	out := append([]string(nil), lines[:maxLines]...)
	out[maxLines-1] = TruncateText(out[maxLines-1], width-4) + " ..."
	return out, true
}

// inputStyles returns the text field styles: no colour on the prompt, the
// text or the cursor, as the fields looked before Bubbles v2.
func inputStyles() textinput.Styles {
	s := textinput.DefaultDarkStyles()
	s.Focused.Prompt = lipgloss.NewStyle()
	s.Blurred.Prompt = lipgloss.NewStyle()
	s.Blurred.Text = lipgloss.NewStyle()
	s.Cursor.Color = nil
	return s
}

// maxSummaryLines is how much of a call shows before v expands it.
const maxSummaryLines = 3

// renderApprovalOverlay renders the prompt for the given approval. maxHeight
// is the most lines it may use; 0 means no limit. source and status go on the
// title line.
func renderApprovalOverlay(ap *approvalPrompt, width, maxHeight int, source, status string) string {
	// Clear what the last frame found out about the prompt.
	ap.scroll.max, ap.ruleScroll.max, ap.low = 0, 0, false
	p := ap.panel(width, source, status, false)
	if maxHeight > 0 && p.height(false) > maxHeight {
		// The rule gives way before the command.
		p = ap.panel(width, source, status, true)
	}
	return p.render(width, maxHeight)
}

// panel builds the panel of the prompt. ruleApart puts a rule that takes more
// than one line in a section of its own.
func (ap *approvalPrompt) panel(width int, source, status string, ruleApart bool) panel {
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
		p.sections = append(p.sections, optionSections(ap, width, ruleApart)...)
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

// canEditRule reports whether e edits the rule of Allow always. Editing is
// disabled for sudo.
func (ap *approvalPrompt) canEditRule() bool {
	return !ap.needsSudo && (ap.req.Tool == "shell" || ap.req.Tool == "web_fetch")
}

// summarySection shows the call itself: the command, path, URL or other main
// argument. An expanded one that does not fit is a window.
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
		key = "Tab" // v would be typed into the password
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

// wrapArg returns the call wrapped to width columns. A prompt is drawn again
// and again while it waits, so the lines are kept.
func (ap *approvalPrompt) wrapArg(width int) []string {
	if ap.wrappedW != width {
		ap.wrapped, ap.wrappedW = WrapText(ap.arg, width), width
	}
	return ap.wrapped
}

const (
	// maxPathLines is the most lines of a path that v shows.
	maxPathLines = 8
	// minPathWidth is the least of a path that is worth showing beside the
	// note.
	minPathWidth = 12
)

// pathSection is the summary of an edit or write: the path and the note of the
// preview. A path that is too long is cut in the middle, because its end says
// which file it is.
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

// addNote puts note after the last line, or below it when it does not fit.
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

// infoSection holds the lines right below the call: the folder it runs in,
// the auto mode reason and the control character warning. The short form has no
// reason.
func infoSection(ap *approvalPrompt, width int) panelSection {
	s := panelSection{tight: true, short: []string{}}
	textW := panelTextWidth(width)
	if ap.dirLine != "" {
		// The folder says where the call acts: cut only in the middle.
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

// fieldSection is a label with a text field below it, and the error of the
// last try.
func fieldSection(label string, in *textinput.Model, errText string, width int) panelSection {
	// The prompt "> " and the cursor take three columns.
	in.SetWidth(max(panelTextWidth(width)-3, 1))
	lines := []string{panelIndent + label, panelIndent + in.View()}
	if errText != "" {
		lines = append(lines, wrapStyled("Error: "+errText, width, tlTheme.ErrText)...)
	}
	return panelSection{lines: lines}
}

// wrapStyled wraps text to the width of a panel and renders each line.
func wrapStyled(text string, width int, st lipgloss.Style) []string {
	lines := WrapText(text, panelTextWidth(width))
	for i, l := range lines {
		lines[i] = panelIndent + st.Render(l)
	}
	return lines
}

// Labels for the auto mode line on the approval prompt.
const (
	autoReasonLabel = "Classifier:"
	autoErrorLabel  = "Classifier failed:"
)

var autoLabelStyle = lipgloss.NewStyle().Bold(true)

// autoModeLines returns the auto mode line for the prompt, wrapped to width
// and capped at 3 lines: why the classifier flagged the call, or why it
// could not judge it. The text follows a fixed label in plain style, below
// the command, so text from the model or the tool input cannot pass as the
// prompt's own header.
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

// passwordSection is the password field of a sudo prompt, and the error of the
// last try.
func passwordSection(ap *approvalPrompt, width int) panelSection {
	const label = "Password  "
	// One column for the cursor. The field stays on one line, so a long
	// password scrolls.
	ap.passwordInput.SetWidth(max(panelTextWidth(width)-len(label)-1, 1))
	lines := []string{panelIndent + label + ap.passwordInput.View()}
	if ap.sudoErr != "" {
		lines = append(lines, panelIndent+tlTheme.PanelSudo.Bold(true).Render(ap.sudoErr))
	}
	return panelSection{lines: lines}
}

// controlCharWarning is shown in the approval prompt and sudo dialog when the
// tool call holds control characters, also in the text of an edit or write.
const controlCharWarning = "Warning: this call contains control characters"

// alwaysOff says why Allow always can save no rule: label for the greyed
// option, and reason for the error when it is picked. Both are "" when it can.
func (ap *approvalPrompt) alwaysOff() (label, reason string) {
	switch {
	case ap.req.ConfigWrite:
		// These calls are always asked.
		return "not for this file", "not for gohome config or skill files"
	case ap.needsSudo && ap.pattern == "":
		// Editing is disabled for sudo, so the user cannot add a rule.
		return "not for this command", "not available for this command"
	}
	return "", ""
}
