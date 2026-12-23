package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// promptGuardDelay is how long guardPrompts lasts.
const promptGuardDelay = time.Second

// guardPrompts makes approval prompts, open or new, drop all input but Ctrl+C
// for a moment, because a key for another screen may still arrive: 1, 2 or
// Enter would allow the call.
func (m *Model) guardPrompts() { m.promptsDeafUntil = m.now().Add(promptGuardDelay) }

func (m *Model) promptsDeaf() bool { return m.now().Before(m.promptsDeafUntil) }

// handleApprovalReq processes an incoming approval request. If no prompt is
// open and the background menu is closed, it becomes the active prompt;
// otherwise it is appended to the FIFO prompt queue. A password-only request
// is answered at once from the sudo password cache when caching is on and a
// password is stored.
func (m *Model) handleApprovalReq(msg ApprovalReqMsg) {
	if m.replyFromCache(msg.Req, msg.Reply) {
		return
	}
	m.showPrompt(queuedPrompt{approval: newApprovalPrompt(msg.Req, msg.Reply)})
	m.setActivity(msg.Req.SessionID, "Waiting for approval")
}

// showApproval makes ap the active prompt. The first prompt of a parked run
// drops early input.
func (m *Model) showApproval(ap *approvalPrompt) {
	m.activeApproval = ap
	if m.guardNextPrompt {
		m.guardNextPrompt = false
		m.guardPrompts()
	}
}

// handleApprovalKey routes a key press when an approval prompt is active.
// It returns a Cmd (may be nil).
func (m *Model) handleApprovalKey(msg tea.KeyPressMsg) tea.Cmd {
	ap := m.activeApproval
	if msg.String() == "ctrl+z" {
		// The menu does not open over a prompt. The user may not have seen the
		// prompt yet, so the next key can be meant for the menu.
		m.guardPrompts()
		return nil
	}
	if m.promptsDeaf() {
		return nil
	}
	if ap.sudoStage {
		return m.handleSudoPasswordKey(msg)
	}

	if ap.steering {
		switch msg.String() {
		case "enter":
			steer := strings.TrimSpace(ap.steerInput.Value())
			return m.resolveApproval(guard.ApprovalDecision{
				Outcome:      guard.DenySteer,
				SteerMessage: steer,
			})
		case "esc":
			// Cancel steer, return to approval menu.
			ap.steering = false
			ap.steerInput.SetValue("")
			ap.steerInput.Blur()
			return nil
		}
		var cmd tea.Cmd
		ap.steerInput, cmd = ap.steerInput.Update(msg)
		return cmd
	}

	if ap.editing {
		switch msg.String() {
		case "enter":
			// Confirm the edited pattern; keep editing if it is invalid.
			rule, warn, err := guard.NormalizeRule(ap.req.Tool, ap.patternInput.Value())
			if err != nil {
				ap.patternErr = err.Error()
				return nil
			}
			if ap.req.Tool == "shell" {
				ap.patternWarn = warn
			} else {
				// A web_fetch host is shown in its stored form.
				ap.patternInput.SetValue(rule)
			}
			ap.patternErr = ""
			ap.pattern = ap.patternInput.Value()
			ap.editing = false
			ap.patternInput.Blur()
			return nil
		case "esc":
			// Revert: restore original pattern, exit edit mode.
			ap.patternInput.SetValue(ap.pattern)
			ap.patternErr = ""
			ap.editing = false
			ap.patternInput.Blur()
			return nil
		}
		ap.patternErr = ""
		var cmd tea.Cmd
		ap.patternInput, cmd = ap.patternInput.Update(msg)
		return cmd
	}

	// PgUp/PgDown scroll an expanded summary that does not fit, otherwise
	// the timeline.
	if m.scrollApprovalSummary(msg) || m.scrollApprovalPage(msg) {
		return nil
	}

	switch key, r := msg.String(), keyRune(msg); {
	case key == "up":
		ap.patternErr = ""
		if ap.selected > 0 {
			ap.selected--
		}
	case key == "down":
		ap.patternErr = ""
		if ap.selected < 4 {
			ap.selected++
		}
	case key == "enter":
		return m.chooseApprovalOption(ap.selected)
	case key == "esc":
		return m.resolveApproval(guard.ApprovalDecision{Outcome: guard.Deny})
	case r >= '1' && r <= '5':
		return m.chooseApprovalOption(int(r - '1'))
	case r == 'v' || r == 'V':
		ap.expandedSummary = !ap.expandedSummary
	case r == 'e' && !ap.needsSudo && (ap.req.Tool == "shell" || ap.req.Tool == "web_fetch"):
		ap.editing = true
		ap.patternInput.SetValue(ap.pattern)
		ap.patternInput.Focus()
		ap.patternInput.CursorEnd()
	}
	return nil
}

// chooseApprovalOption acts on menu option i: 0 Allow once, 1 Allow always,
// 2 Deny and stop, 3 Deny and steer (opens the steer field), 4 Deny and
// continue.
func (m *Model) chooseApprovalOption(i int) tea.Cmd {
	ap := m.activeApproval
	switch i {
	case 0:
		return m.allowApproval(guard.AllowOnce)
	case 1:
		return m.allowApproval(guard.AllowAlways)
	case 2:
		return m.resolveApproval(guard.ApprovalDecision{Outcome: guard.Deny})
	case 3:
		ap.steering = true
		ap.steerInput.Focus()
	case 4:
		return m.resolveApproval(guard.ApprovalDecision{Outcome: guard.DenyContinue})
	}
	return nil
}

// scrollApprovalSummary scrolls an expanded summary that is taller than the
// prompt box on PgUp/PgDown. It reports whether the key was handled.
func (m *Model) scrollApprovalSummary(msg tea.KeyPressMsg) bool {
	ap := m.activeApproval
	if !ap.expandedSummary || ap.scrollMax == 0 {
		return false
	}
	step := max(ap.scrollWin-1, 1)
	switch msg.String() {
	case "pgup":
		ap.scroll = max(ap.scroll-step, 0)
	case "pgdown":
		ap.scroll = min(ap.scroll+step, ap.scrollMax)
	default:
		return false
	}
	return true
}

// scrollApprovalPage scrolls the timeline on PgUp/PgDown while an approval is
// active. It reports whether the key was handled.
func (m *Model) scrollApprovalPage(msg tea.KeyPressMsg) bool {
	key := msg.String()
	if key != "pgup" && key != "pgdown" {
		return false
	}
	m.scrollPage(key == "pgdown")
	return true
}

// allowApproval resolves an Allow decision. Sudo commands first open the
// password stage; the decision is sent when the password is submitted.
// Allow always on a shell call with an invalid or empty pattern shows the
// error and keeps the prompt open.
func (m *Model) allowApproval(outcome guard.ApprovalOutcome) tea.Cmd {
	ap := m.activeApproval
	if outcome == guard.AllowAlways && ap.req.ConfigWrite {
		ap.patternErr = "Allow always is " + allowAlwaysConfigWrite
		return nil
	}
	if outcome == guard.AllowAlways && ap.req.Tool == "shell" {
		if ap.needsSudo && ap.pattern == "" {
			ap.patternErr = "Allow always is " + allowAlwaysUnavailable
			return nil
		}
		if _, err := guard.NormalizePattern(ap.pattern); err != nil {
			ap.patternErr = err.Error()
			return nil
		}
	}
	ap.patternErr = ""
	if !ap.needsSudo {
		return m.resolveApproval(m.buildApprovalDecision(outcome))
	}
	if m.settings.CacheSudoPassword && m.sudoPasswordCache != "" {
		m.addNotice(ap.req.SessionID, "Using cached sudo password")
		dec := m.buildApprovalDecision(outcome)
		dec.SudoPassword = m.sudoPasswordCache
		return m.resolveApproval(dec)
	}
	ap.sudoStage = true
	ap.sudoOutcome = outcome
	ap.sudoErr = ""
	ap.passwordInput.SetValue("")
	return ap.passwordInput.Focus()
}

// addNotice appends a notice to the session's timeline without forcing the
// view to scroll, so a user who scrolled up keeps their position.
func (m *Model) addNotice(sessionID, text string) {
	sv := m.getOrCreateSession(sessionID, 1)
	sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindNotice, Text: text})
	if sessionID == m.focused {
		m.rebuildViewport()
	}
}

// sudoRejected reports whether shell output contains sudo's standard
// wrong-password messages, or the pre-auth failure marker the shell tool
// prints, which does not depend on the sudo locale.
func sudoRejected(output string) bool {
	return strings.Contains(output, tools.SudoPreauthFailedMarker) ||
		strings.Contains(output, "Sorry, try again") ||
		strings.Contains(output, "incorrect password attempt")
}

// handleSudoPasswordKey routes keys while the password stage is open. Every
// key except Enter, Esc, Tab and PgUp/PgDown goes to the password field. Tab
// toggles the full command, since 'v' would be typed into the password.
func (m *Model) handleSudoPasswordKey(msg tea.KeyPressMsg) tea.Cmd {
	ap := m.activeApproval
	if m.scrollApprovalSummary(msg) || m.scrollApprovalPage(msg) {
		return nil
	}
	switch msg.String() {
	case "tab":
		ap.expandedSummary = !ap.expandedSummary
		return nil
	case "enter":
		if ap.passwordInput.Value() == "" {
			ap.sudoErr = "Password required"
			return nil
		}
		return m.resolveApproval(m.buildApprovalDecision(ap.sudoOutcome))
	case "esc":
		// A password-only prompt has no menu to return to.
		if ap.req.PasswordOnly {
			return m.resolveApproval(guard.ApprovalDecision{Outcome: guard.Deny})
		}
		ap.sudoStage = false
		ap.sudoErr = ""
		ap.passwordInput.SetValue("")
		ap.passwordInput.Blur()
		return nil
	}
	ap.sudoErr = ""
	var cmd tea.Cmd
	ap.passwordInput, cmd = ap.passwordInput.Update(msg)
	return cmd
}

// buildApprovalDecision creates an ApprovalDecision for the given outcome,
// attaching sudo password and pattern as appropriate.
func (m *Model) buildApprovalDecision(outcome guard.ApprovalOutcome) guard.ApprovalDecision {
	dec := guard.ApprovalDecision{Outcome: outcome}
	if m.activeApproval.needsSudo {
		dec.SudoPassword = m.activeApproval.passwordInput.Value()
	}
	if outcome == guard.AllowAlways {
		dec.SavedPattern = m.activeApproval.pattern
	}
	return dec
}

// resolveApproval sends dec on the active approval's reply channel and clears
// the active approval. The next queued prompt (if any) is promoted to active.
func (m *Model) resolveApproval(dec guard.ApprovalDecision) tea.Cmd {
	if m.activeApproval == nil {
		return nil
	}
	if m.settings.CacheSudoPassword && m.activeApproval.needsSudo && dec.SudoPassword != "" {
		m.sudoPasswordCache = dec.SudoPassword
	}
	reqSession := m.activeApproval.req.SessionID
	m.activeApproval.reply <- dec
	m.activeApproval = nil
	m.promotePrompt()

	if m.promptOpen() || (dec.Outcome != guard.AllowOnce && dec.Outcome != guard.AllowAlways) {
		return nil
	}
	m.setActivity(reqSession, "Processing")
	m.spinner.Start("") // the text comes from the activity
	return m.spinnerTickCmd()
}

// dismissAllPrompts denies the open and every queued approval, stops the
// open and every queued question, and clears them. Reply channels are
// buffered, so the sends do not block.
func (m *Model) dismissAllPrompts() {
	open := queuedPrompt{approval: m.activeApproval, question: m.activeQuestion}
	for _, p := range append([]queuedPrompt{open}, m.promptQueue...) {
		if p.approval != nil {
			p.approval.reply <- guard.ApprovalDecision{Outcome: guard.Deny}
		}
		if p.question != nil {
			p.question.reply <- QuestionReply{Stop: true}
		}
	}
	m.activeApproval, m.activeQuestion, m.promptQueue = nil, nil, nil
}

// replyFromCache answers a password-only request with the cached sudo
// password when caching is on and a password is stored. It reports whether
// the request was answered. Answering ahead of other queued approvals is
// intended: the command is already whitelisted and needs no user input.
// The reply channel is buffered, so the send does not block.
func (m *Model) replyFromCache(req guard.ApprovalRequest, reply chan guard.ApprovalDecision) bool {
	if !req.PasswordOnly || !m.settings.CacheSudoPassword || m.sudoPasswordCache == "" {
		return false
	}
	m.addNotice(req.SessionID, "Using cached sudo password")
	reply <- guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: m.sudoPasswordCache}
	return true
}

// promotePrompt pops the next prompt from the FIFO queue (if any) and
// opens it. Password-only prompts that can be answered
// from the cache (filled while they waited) are answered and skipped.
func (m *Model) promotePrompt() {
	for !m.promptOpen() && len(m.promptQueue) > 0 {
		next := m.promptQueue[0]
		m.promptQueue[0] = queuedPrompt{}
		m.promptQueue = m.promptQueue[1:]
		if ap := next.approval; ap == nil || !m.replyFromCache(ap.req, ap.reply) {
			m.openPrompt(next)
		}
	}
}

// notificationLine returns a warning string when prompts are queued or held,
// another session is in-flight, or a context warning is active, or "" when quiet.
func (m *Model) notificationLine() string {
	if n := len(m.promptQueue); n > 0 {
		if !m.promptOpen() { // held while the background menu is open
			return fmt.Sprintf("! %d tool call(s) waiting for approval", n)
		}
		return fmt.Sprintf("! %d more prompt(s) queued", n)
	}
	for _, id := range m.order {
		if id != m.focused {
			if sv, ok := m.sessions[id]; ok && sv.InFlight {
				return fmt.Sprintf("! [%s] is running", id)
			}
		}
	}
	if m.contextNotice != "" {
		return m.contextNotice
	}
	return ""
}
