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

	// scroll is the first visible line of the expanded summary. scrollMax is
	// the largest valid scroll, set at render time; 0 means everything fits.
	scroll    int
	scrollMax int
	scrollWin int // visible summary lines when scrollable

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
	rawArg, fallback := rawToolArg(req.Tool, string(req.Input))
	arg, argCtl := showControls(rawArg)
	if fallback {
		arg = shortSummary(arg)
	}
	var dirLine string
	if req.Dir != "" {
		dir, dirCtl := showControls(req.Dir)
		dirLine = "in " + dir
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

// approvalSummaryLine builds a single contextual line describing the tool call
// (e.g. "shell: git status", "read: path/to/file").
func approvalSummaryLine(ap *approvalPrompt, focusedSessionID string) string {
	prefix := sessionPrefix(ap, focusedSessionID)
	if ap.arg != "" {
		return fmt.Sprintf("%s%s: %s", prefix, ap.toolLabel, ap.arg)
	}
	return prefix + ap.toolLabel
}

// sessionPrefix returns "[sid] " when the request comes from a session other
// than the focused one, and "" otherwise.
func sessionPrefix(ap *approvalPrompt, focusedSessionID string) string {
	if ap.req.SessionID != focusedSessionID {
		return fmt.Sprintf("[%s] ", ap.req.SessionID)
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

// renderApprovalOverlay renders the approval prompt box for the given prompt.
// maxHeight is the most lines the box may use; 0 means no limit. An expanded
// summary that does not fit is shown as a window that PgUp/PgDn move.
func renderApprovalOverlay(ap *approvalPrompt, width, maxHeight int, focusedSessionID string) string {
	if ap.sudoStage {
		return renderSudoDialog(ap, width, maxHeight, focusedSessionID)
	}

	var sb strings.Builder

	summary := approvalSummaryLine(ap, focusedSessionID)
	boxW := approvalBoxWidth(width)
	// Style.Width includes the horizontal padding (1 each side).
	contentW := boxW - 2

	wrapped := WrapText(summary, contentW)
	info := infoLines(ap, contentW, autoModeLines(ap.req, contentW))
	var tail strings.Builder
	if ap.steering {
		tail.WriteString("\nSteer message (Enter to send, Esc to cancel):\n")
		tail.WriteString(ap.steerInput.View())
	} else {
		// While the pattern is edited, no option is marked.
		marker := func(i int) string {
			if ap.selected == i && !ap.editing {
				return "> "
			}
			return "  "
		}
		fmt.Fprintf(&tail, "\n%s[1] Allow once\n", marker(0))
		// Editing is disabled for sudo, so sudo prompts get no edit hint.
		switch {
		case ap.editing:
			fmt.Fprintf(&tail, "%s[2] Allow always  %s\n", marker(1), ap.patternInput.View())
		case ap.req.ConfigWrite:
			fmt.Fprintf(&tail, "%s[2] Allow always  (%s)\n", marker(1), allowAlwaysConfigWrite)
		case ap.needsSudo && ap.pattern == "":
			fmt.Fprintf(&tail, "%s[2] Allow always  (%s)\n", marker(1), allowAlwaysUnavailable)
		case ap.needsSudo:
			fmt.Fprintf(&tail, "%s[2] Allow always  %s\n", marker(1), ap.pattern)
		case ap.req.Tool == "web_fetch" && ap.pattern == "":
			fmt.Fprintf(&tail, "%s[2] Allow always  (every web_fetch call)  (e edit)\n", marker(1))
		case ap.req.Tool != "shell" && ap.req.Tool != "web_fetch":
			fmt.Fprintf(&tail, "%s[2] Allow always  (every %s call)\n", marker(1), ap.toolLabel)
		case ap.pattern == "":
			fmt.Fprintf(&tail, "%s[2] Allow always  (e edit)\n", marker(1))
		default:
			fmt.Fprintf(&tail, "%s[2] Allow always  %s  (e edit)\n", marker(1), ap.pattern)
		}
		fmt.Fprintf(&tail, "%s[3] Deny and stop\n", marker(2))
		fmt.Fprintf(&tail, "%s[4] Deny and steer\n", marker(3))
		fmt.Fprintf(&tail, "%s[5] Deny and continue\n", marker(4))
		if ap.patternWarn != "" && ap.pattern != "" && !ap.editing {
			fmt.Fprintf(&tail, "Warning: %s\n", sanitizeText(ap.patternWarn))
		}
		if ap.patternErr != "" {
			fmt.Fprintf(&tail, "Error: %s\n", ap.patternErr)
		}
		if ap.editing {
			tail.WriteString("(Enter to confirm, Esc to cancel)")
		} else {
			tail.WriteString("Esc: deny and stop | arrows to navigate")
			if ap.parked {
				tail.WriteString(" | " + notNowKey)
			}
		}
	}

	// Lines left for the summary: the box minus its border, the blank line
	// before the options, the options and the info lines.
	avail := 0
	if maxHeight > 0 {
		used := 2 + 1 + strings.Count(tail.String(), "\n") + 1 + len(info)
		avail = max(maxHeight-used, 1)
	}

	ap.scrollMax = 0
	if ap.expandedSummary {
		sb.WriteString(scrollWindow(ap, wrapped, avail))
	} else {
		const maxSummaryLines = 3
		capped, truncated := capLines(wrapped, maxSummaryLines, contentW)
		sb.WriteString(strings.Join(capped, "\n"))
		if truncated {
			sb.WriteString("\n(v to expand)")
		}
	}
	sb.WriteString("\n")
	for _, l := range info {
		sb.WriteString(l + "\n")
	}
	sb.WriteString(tail.String())

	inner := sb.String()
	// Style.Width includes the border.
	return approvalBoxStyle.Width(boxW + approvalBoxStyle.GetHorizontalBorderSize()).Render(inner)
}

// approvalBoxWidth is the width of the approval and sudo boxes, without the
// border.
func approvalBoxWidth(width int) int {
	return max(width-4, 20)
}

// infoLines are the lines shown below the command: the folder it runs in,
// the extra lines (the auto mode reason) and the control character warning.
func infoLines(ap *approvalPrompt, contentW int, extra []string) []string {
	var lines []string
	if ap.dirLine != "" {
		lines = append(lines, TruncateText(ap.dirLine, contentW))
	}
	lines = append(lines, extra...)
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
// limit). When they do not fit, it shows a window at ap.scroll with a position
// hint and sets ap.scrollMax and ap.scrollWin for PgUp/PgDn.
func scrollWindow(ap *approvalPrompt, lines []string, avail int) string {
	if avail == 0 || len(lines) <= avail {
		return strings.Join(lines, "\n")
	}
	// Keep one line for the position hint.
	win := max(avail-1, 1)
	ap.scrollMax = len(lines) - win
	ap.scrollWin = win
	ap.scroll = min(max(ap.scroll, 0), ap.scrollMax)
	return strings.Join(lines[ap.scroll:ap.scroll+win], "\n") +
		fmt.Sprintf("\n(lines %d-%d of %d, PgUp/PgDn to scroll)", ap.scroll+1, ap.scroll+win, len(lines))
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
func renderSudoDialog(ap *approvalPrompt, width, maxHeight int, focusedSessionID string) string {
	boxW := approvalBoxWidth(width)
	// Style.Width includes the horizontal padding (1 each side).
	contentW := boxW - 2

	header := sessionPrefix(ap, focusedSessionID) + "SUDO PASSWORD REQUIRED"
	info := infoLines(ap, contentW, nil)

	const maxCmdLines = 3
	cmdLines := WrapText(ap.arg, contentW)
	truncated := false
	ap.scrollMax = 0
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

// allowAlwaysUnavailable labels Allow always on a sudo prompt with no
// suggested pattern. Editing is disabled for sudo, so no rule can be saved.
const allowAlwaysUnavailable = "not available for this command"

// allowAlwaysConfigWrite labels Allow always on a write or edit to a gohome
// config file or a skill file. These calls are always asked, so no rule can be
// saved.
const allowAlwaysConfigWrite = "not for gohome config or skill files"
