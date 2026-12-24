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
const notNowKey = "Ctrl+C: not now, quit"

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
		preview:       newCallPreview(req.Tool, req.Input),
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
	label := ""
	if m.sessions[sessionID] != nil {
		label = m.childChipLabel(sessionID, maxSourceWidth)
	}
	if label == "" || label == sessionID { // a view without a task is titled with its ID
		label = "a subagent"
	}
	return subagentMarks[stateRunning] + " " + label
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

var approvalBoxStyle = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	Padding(0, 1).
	BorderForeground(lipgloss.Color("3"))

// maxSummaryLines is how much of a call shows before v expands it.
const maxSummaryLines = 3

// renderApprovalOverlay renders the prompt for the given approval. maxHeight
// is the most lines it may use; 0 means no limit. source and status go on the
// title line.
func renderApprovalOverlay(ap *approvalPrompt, width, maxHeight int, source, status string) string {
	if ap.sudoStage {
		return renderSudoDialog(ap, width, maxHeight, source)
	}
	p := panel{title: approvalTitle(ap), source: source, status: status}
	p.sections = append(p.sections, summarySection(ap, width))
	if info := infoSection(ap, width); len(info.lines) > 0 {
		p.sections = append(p.sections, info)
	}
	if ap.preview.hasContent() {
		p.sections = append(p.sections, ap.preview.section(ap.expandedSummary, &ap.scroll, width))
	}
	switch {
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
		p.sections = append(p.sections, optionSections(ap, width)...)
		p.keys = []panelKey{{"arrows choose", 3}, {"Enter confirm", 1}}
		if ap.canEditRule() {
			p.keys = append(p.keys, panelKey{"e edit rule", 2})
		}
		p.keys = append(p.keys, panelKey{"Esc deny and stop", 0})
	}
	if ap.parked && !ap.steering && !ap.editing {
		p.keys = append(p.keys, panelKey{notNowKey, 0})
	}
	return p.render(width, maxHeight)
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
	rest := strings.Repeat(" ", len(lead))
	textW := max(panelTextWidth(width)-len(lead)+len(panelIndent), 1)
	draw := func(lines []string) []string {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = rest + tlTheme.ToolName.Render(l)
			if i == 0 {
				out[i] = lead + tlTheme.ToolName.Render(l)
			}
		}
		return out
	}
	wrapped := WrapText(ap.arg, textW)
	if ap.expandedSummary {
		s := panelSection{lines: draw(wrapped), scroll: &ap.scroll, hint: "v show less"}
		if ap.preview != nil {
			s.scroll = nil // the preview scrolls
			s.lines = addNote(s.lines, ap.preview.note, width)
		}
		return s
	}
	hint := tlTheme.Hint.Render(panelIndent + "v shows the full call")
	if ap.req.Tool == "shell" {
		hint = tlTheme.Hint.Render(panelIndent + "v shows the full command")
	}
	s := panelSection{}
	capped, cut := capLines(wrapped, maxSummaryLines, textW)
	s.lines = draw(capped)
	if cut {
		s.lines = append(s.lines, hint)
	}
	if ap.preview != nil {
		s.lines = addNote(s.lines, ap.preview.note, width)
	}
	if first, more := capLines(wrapped, 1, textW); more {
		s.short = append(draw(first), hint)
	}
	return s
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
// the auto mode reason and the control character warning. The short form keeps
// the warning.
func infoSection(ap *approvalPrompt, width int) panelSection {
	s := panelSection{tight: true}
	textW := panelTextWidth(width)
	if ap.dirLine != "" {
		s.lines = append(s.lines, panelIndent+tlTheme.Hint.Render(TruncateText(ap.dirLine, textW)))
	}
	for _, l := range autoModeLines(ap.req, textW) {
		s.lines = append(s.lines, panelIndent+l)
	}
	if ap.hasControls {
		warn := sudoHeaderStyle.Render(controlCharWarning)
		s.lines = append(s.lines, panelIndent+warn)
		s.short = []string{panelIndent + warn}
	} else {
		s.short = []string{}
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

// approvalBoxWidth is the width of the approval and sudo boxes, without the
// border.
func approvalBoxWidth(width int) int {
	return max(width-4, 20)
}

// infoLines are the lines shown below the command of the sudo dialog: the
// folder it runs in and the control character warning.
func infoLines(ap *approvalPrompt, contentW int) []string {
	var lines []string
	if ap.dirLine != "" {
		lines = append(lines, TruncateText(ap.dirLine, contentW))
	}
	if ap.hasControls {
		lines = append(lines, sudoHeaderStyle.Render(controlCharWarning))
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

// scrollWindow returns the expanded lines that fit in avail lines (0 means no
// limit). When they do not fit, it shows a window with a position hint.
func scrollWindow(ap *approvalPrompt, lines []string, avail int) string {
	if avail == 0 || len(lines) <= avail {
		return strings.Join(lines, "\n")
	}
	s := panelSection{lines: lines, scroll: &ap.scroll}
	s.window(max(avail-1, 1))
	return strings.Join(s.draw(), "\n")
}

var (
	sudoBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			Padding(0, 1).
			BorderForeground(lipgloss.Color("9"))
	sudoHeaderStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("9"))
)

// renderSudoDialog renders the password stage of a sudo approval. maxHeight
// caps the box the same way as in renderApprovalOverlay.
func renderSudoDialog(ap *approvalPrompt, width, maxHeight int, source string) string {
	boxW := approvalBoxWidth(width)
	// Style.Width includes the horizontal padding (1 each side).
	contentW := boxW - 2

	header := "SUDO PASSWORD REQUIRED"
	if source != "" {
		header += " (" + source + ")"
	}
	info := infoLines(ap, contentW)

	const maxCmdLines = 3
	cmdLines := WrapText(ap.arg, contentW)
	truncated := false
	ap.scroll.max = 0
	if ap.expandedSummary {
		// Lines left for the command: the box minus its border, the header,
		// the blank line, the password, error and hint lines and the info
		// lines.
		avail := 0
		if maxHeight > 0 {
			avail = max(maxHeight-2-5-len(info), 1)
		}
		cmdLines = []string{scrollWindow(ap, cmdLines, avail)}
	} else {
		cmdLines, truncated = capLines(cmdLines, maxCmdLines, contentW)
	}

	const pwLabel = "Password: "
	// Keep the field on one line so long passwords scroll instead of wrapping.
	ap.passwordInput.SetWidth(max(contentW-len(pwLabel)-1, 1))

	var sb strings.Builder
	sb.WriteString(sudoHeaderStyle.Render(header))
	sb.WriteString("\n")
	sb.WriteString(strings.Join(cmdLines, "\n"))
	sb.WriteString("\n")
	for _, l := range info {
		sb.WriteString(l + "\n")
	}
	sb.WriteString("\n")
	sb.WriteString(pwLabel)
	sb.WriteString(ap.passwordInput.View())
	sb.WriteString("\n")
	if ap.sudoErr != "" {
		sb.WriteString(sudoHeaderStyle.Render(ap.sudoErr))
	}
	sb.WriteString("\n")
	switch {
	case ap.req.PasswordOnly:
		sb.WriteString("Enter: run | Esc: deny")
	case ap.parked:
		sb.WriteString("Enter: run | Esc: back")
	default:
		sb.WriteString("Enter: run | Esc: back | Ctrl+C: deny")
	}
	if ap.parked {
		sb.WriteString(" | " + notNowKey)
	}
	if truncated {
		sb.WriteString(" | Tab: full command")
	}

	// Style.Width includes the border.
	return sudoBoxStyle.Width(boxW + sudoBoxStyle.GetHorizontalBorderSize()).Render(sb.String())
}

// controlCharWarning is shown in the approval prompt and sudo dialog when the
// tool call holds control characters.
const controlCharWarning = "Warning: command contains control characters"

// allowAlwaysUnavailable is the error of Allow always on a sudo prompt with no
// suggested pattern. Editing is disabled for sudo, so no rule can be saved.
const allowAlwaysUnavailable = "not available for this command"

// allowAlwaysConfigWrite is the error of Allow always on a write or edit to a gohome
// config file or a skill file. These calls are always asked, so no rule can be
// saved.
const allowAlwaysConfigWrite = "not for gohome config or skill files"
