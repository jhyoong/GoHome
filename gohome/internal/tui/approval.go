package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

type ApprovalReqMsg struct {
	req   guard.ApprovalRequest
	reply chan guard.ApprovalDecision
	file  targetFile
}

func newApprovalReq(req guard.ApprovalRequest) ApprovalReqMsg {
	return ApprovalReqMsg{
		req:   req,
		reply: make(chan guard.ApprovalDecision, 1),
		file:  readTargetFile(req.Tool, req.Input, req.Dir),
	}
}

type approvalStage int

const (
	stageMenu approvalStage = iota
	stageRule
	stageSteer
	stagePassword
)

type approvalPrompt struct {
	stage approvalStage

	req     guard.ApprovalRequest
	reply   chan guard.ApprovalDecision
	pattern string

	everyURL bool

	toolLabel string

	arg         string
	noMain      bool
	hasControls bool

	args     []callArg
	argRows  []string
	argRowsW int

	wrapped  []string
	wrappedW int
	marks    []string

	preview *callPreview

	notes []string

	selected int

	patternInput textinput.Model
	patternErr   string
	patternWarn  string

	expandedSummary bool

	scroll     scrollState
	ruleScroll scrollState

	low bool

	columns int

	subagent bool

	steerInput textinput.Model

	needsSudo     bool
	sudoOutcome   guard.ApprovalOutcome
	sudoErr       string
	passwordInput textinput.Model

	parked bool
}

const notNowKey = "Ctrl+C not now, quit"

var onOneLine = strings.NewReplacer("\n", " ", "\t", " ")

func newApprovalPrompt(msg ApprovalReqMsg) *approvalPrompt {
	req := msg.req
	pattern, warning := req.SuggestedPattern, req.PatternWarning
	if sanitizeText(pattern) != pattern {
		pattern, warning = "", ""
	}
	toolLabel, toolCtl := promptText(req.Tool)
	toolLabel = onOneLine.Replace(toolLabel)
	rawArg, hasMain, rawArgs := splitCall(req.Tool, req.Input)
	arg, argCtl := promptText(rawArg)
	arg = expandTabs(arg)
	var notes []string
	if req.Dir != "" {
		dir, dirCtl := promptText(req.Dir)
		notes = append(notes, "in "+onOneLine.Replace(dir))
		argCtl = argCtl || dirCtl
	}

	if req.Tool == "web_fetch" {
		if host := guard.ConvertedHost(req.Input); host != "" {
			notes = append(notes, "goes to "+host)
		}
	}

	preview := newCallPreview(req.Tool, req.Input, msg.file)
	if preview != nil && preview.controls {
		argCtl = true
	}
	var args []callArg
	for _, a := range rawArgs {
		if preview.covers(a.name) {
			continue
		}
		clean, ctl := a.shown()
		args, argCtl = append(args, clean), argCtl || ctl
	}

	rule := newField("> ", "pattern")
	if req.Tool == "web_fetch" {
		rule.Placeholder = "host, or empty for every URL"
	}
	rule.SetValue(pattern)
	password := newField("", "")
	password.EchoMode = textinput.EchoPassword

	ap := &approvalPrompt{
		req:           req,
		reply:         msg.reply,
		pattern:       pattern,
		patternWarn:   warning,
		toolLabel:     toolLabel,
		arg:           arg,
		noMain:        !hasMain,
		args:          args,
		notes:         notes,
		preview:       preview,
		hasControls:   toolCtl || argCtl,
		patternInput:  rule,
		steerInput:    newField("> ", "steer message"),
		needsSudo:     req.NeedsSudoPassword,
		passwordInput: password,
	}
	if req.PasswordOnly {
		ap.sudoOutcome = guard.AllowOnce
		ap.open(stagePassword)
	}
	return ap
}

func (ap *approvalPrompt) field() *textinput.Model {
	switch ap.stage {
	case stageRule:
		return &ap.patternInput
	case stageSteer:
		return &ap.steerInput
	case stagePassword:
		return &ap.passwordInput
	}
	return nil
}

func (ap *approvalPrompt) open(s approvalStage) tea.Cmd {
	if in := ap.field(); in != nil {
		in.Blur()
	}
	ap.stage, ap.patternErr, ap.sudoErr = s, "", ""
	if in := ap.field(); in != nil {
		return in.Focus()
	}
	return nil
}

func (ap *approvalPrompt) edit(msg tea.Msg) tea.Cmd {
	in := ap.field()
	if in == nil {
		return nil
	}
	ap.patternErr, ap.sudoErr = "", ""
	var cmd tea.Cmd
	*in, cmd = in.Update(msg)
	return cmd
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
	out := slices.Clone(lines[:maxLines])
	out[maxLines-1] = TruncateText(out[maxLines-1], width-4) + " ..."
	return out, true
}

func newField(prompt, placeholder string) textinput.Model {
	in := textinput.New()
	in.Prompt, in.Placeholder = prompt, placeholder
	s := textinput.DefaultDarkStyles()
	s.Focused.Prompt = lipgloss.NewStyle()
	s.Blurred.Prompt = lipgloss.NewStyle()
	s.Blurred.Text = lipgloss.NewStyle()
	s.Cursor.Color = nil
	in.SetStyles(s)
	return in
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
	p.sections = append(p.sections, ap.detailSections(width)...)
	switch ap.stage {
	case stagePassword:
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
	case stageSteer:
		p.sections = append(p.sections, fieldSection("Tell it what to do instead", &ap.steerInput, "", width))
		p.keys = []panelKey{{"Enter deny and send", 1}, {"Esc back", 0}}
	case stageRule:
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
	if ap.parked && ap.stage != stageSteer && ap.stage != stageRule {
		p.keys = append(p.keys, panelKey{notNowKey, 0})
	}
	return p
}

func (ap *approvalPrompt) canEditRule() bool {
	return !ap.needsSudo && (ap.req.Tool == "shell" || ap.req.Tool == "web_fetch")
}

func (ap *approvalPrompt) detailSections(width int) []panelSection {
	var out []panelSection
	if ap.preview.hasContent() {
		out = append(out, ap.preview.section(ap.expandedSummary, &ap.scroll, width))
	}
	if ap.preview == nil || !ap.expandedSummary || len(ap.args) == 0 {
		return out
	}
	s := ap.allArgs(width)
	if len(out) > 0 {
		s.lines = append(slices.Clone(s.lines), "")
		s = stackSections(s, out[0])
	}
	s.scroll, s.hint = &ap.scroll, ap.expandKey()+" show less"
	return []panelSection{s}
}

func summarySection(ap *approvalPrompt, width int) panelSection {
	textW := panelTextWidth(width)
	if ap.isCommand() {
		textW = max(textW-len(firstLineMark), 1)
	}
	wrapped := ap.wrapArg(textW)
	drawFrom := func(from int, lines []string) []string {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = panelIndent + ap.mark(from+i) + tlTheme.ToolName.Render(l)
		}
		return out
	}
	draw := func(lines []string) []string { return drawFrom(0, lines) }
	key := ap.expandKey()
	if ap.preview != nil {
		return pathSection(ap, wrapped, draw, tlTheme.Hint.Render(panelIndent+key+" shows the full path"), width)
	}
	if ap.expandedSummary {
		call := panelSection{count: len(wrapped), draw: func(from, to int) []string { return drawFrom(from, wrapped[from:to]) }}
		s := stackSections(call, ap.allArgs(width))
		s.scroll, s.hint = &ap.scroll, key+" show less"
		return s
	}
	capped, cut := capLines(wrapped, maxSummaryLines, textW)
	args, note := ap.briefArgs(width)
	if cut && note == "" {
		note = key + " shows the full call"
		if ap.req.Tool == "shell" {
			note = key + " shows the full command"
		}
	}
	s := panelSection{lines: append(draw(capped), args...)}
	if note != "" {
		s.lines = append(s.lines, tlTheme.Hint.Render(panelIndent+note))
	}
	if len(s.lines) > 1 {
		s.short = []string{panelIndent + ap.mark(0) + ap.shortCall(wrapped, textW)}
	}
	return s
}

func (ap *approvalPrompt) shortCall(wrapped []string, width int) string {
	if len(wrapped) > 0 {
		return ap.shortLine(wrapped[0], len(wrapped) > 1, len(ap.args), width)
	}
	first, cut := ap.args[0].brief(width)
	return ap.shortLine(first, cut, len(ap.args)-1, width)
}

func (ap *approvalPrompt) wrapArg(width int) []string {
	if ap.noMain || ap.wrappedW == width {
		return ap.wrapped
	}
	ap.wrapped, ap.wrappedW, ap.marks = nil, width, nil
	if !ap.isCommand() {
		ap.wrapped = hangText(ap.arg, width)
		return ap.wrapped
	}
	mark := firstLineMark
	for line := range strings.SplitSeq(ap.arg, "\n") {
		for _, row := range WrapText(line, width) {
			ap.wrapped, ap.marks = append(ap.wrapped, row), append(ap.marks, mark)
			mark = wrappedRowMark
		}
		mark = nextLineMark
	}
	return ap.wrapped
}

func (ap *approvalPrompt) isCommand() bool { return ap.req.Tool == "shell" && !ap.noMain }

const (
	firstLineMark  = "$ "
	nextLineMark   = "> "
	wrappedRowMark = "  "
)

func (ap *approvalPrompt) mark(row int) string {
	if row < len(ap.marks) {
		return ap.marks[row]
	}
	return ""
}

const (
	maxPathLines = 8
	minPathWidth = 12
)

func pathSection(ap *approvalPrompt, wrapped []string, draw func([]string) []string, hint string, width int) panelSection {
	textW := panelTextWidth(width)
	note := ap.preview.note
	oneLine := draw([]string{ellipsizeMiddle(ap.arg, textW)})
	if note, w := pathNote(ap, note, textW); w >= 1 {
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
	lines = addNote(lines, note, width)
	if !ap.expandedSummary {
		args, argNote := ap.briefArgs(width)
		lines = append(lines, args...)
		if argNote != "" {
			lines = append(lines, tlTheme.Hint.Render(panelIndent+argNote))
		}
	}
	return panelSection{lines: lines, short: oneLine}
}

func pathNote(ap *approvalPrompt, note string, textW int) (shown string, pathW int) {
	room := func(note string) int { return textW - VisualWidth(note) - 2 }
	if ap.expandedSummary || len(ap.args) == 0 {
		if room(note) < minPathWidth {
			return "", 0
		}
		return note, room(note)
	}
	args := tlTheme.Hint.Render(hiddenArgs(len(ap.args)) + " · " + ap.expandKey())
	if full := note + tlTheme.Hint.Render(" · ") + args; note != "" && room(full) >= minPathWidth {
		return full, room(full)
	}
	return args, max(room(args), 1)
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
	for _, note := range ap.notes {
		short := panelIndent + tlTheme.Hint.Render(ellipsizeMiddle(note, textW))
		if lines := wrapStyled(note, width, tlTheme.Hint); len(lines) <= maxSummaryLines {
			s.lines = append(s.lines, lines...)
		} else {
			s.lines = append(s.lines, short)
		}
		s.short = append(s.short, short)
	}
	if ap.stage != stagePassword {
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

func setInputWidth(in *textinput.Model, width int) {
	if width == in.Width() {
		return
	}
	in.SetWidth(width)
	pos := in.Position()
	in.CursorEnd()
	in.SetCursor(pos)
}

func fieldSection(label string, in *textinput.Model, errText string, width int) panelSection {
	setInputWidth(in, max(panelTextWidth(width)-3, 1))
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
	setInputWidth(&ap.passwordInput, max(panelTextWidth(width)-len(label)-1, 1))
	lines := []string{panelIndent + label + ap.passwordInput.View()}
	if ap.sudoErr != "" {
		lines = append(lines, panelIndent+tlTheme.PanelSudo.Bold(true).Render(ap.sudoErr))
	}
	return panelSection{lines: lines}
}

const controlCharWarning = "Warning: control or invisible characters"

func (ap *approvalPrompt) alwaysError() string {
	if _, reason := ap.alwaysOff(); reason != "" {
		return "Allow always is " + reason
	}
	switch ap.req.Tool {
	case "shell":
		if _, err := guard.NormalizePattern(ap.pattern); err != nil {
			return err.Error()
		}
	case "web_fetch":
		if ap.pattern == "" && !ap.everyURL {
			return "there is no host to save. Press e to type one"
		}
	}
	return ""
}

func (ap *approvalPrompt) alwaysOff() (label, reason string) {
	switch {
	case ap.req.ConfigWrite:
		return "not for this file", "not for gohome config or skill files"
	case ap.needsSudo && ap.pattern == "":
		return "not for this command", "not available for this command"
	}
	return "", ""
}
