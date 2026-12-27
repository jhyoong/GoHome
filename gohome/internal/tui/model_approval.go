package tui

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const promptGuardDelay = time.Second

func (m *Model) guardPrompts() { m.promptsDeafUntil = m.now().Add(promptGuardDelay) }

func (m *Model) promptsDeaf() bool { return m.now().Before(m.promptsDeafUntil) }

const promptDeafMsg = "Key ignored: the prompt had just opened. Press it again."

func (m *Model) handleApprovalReq(msg ApprovalReqMsg) {
	if m.replyFromCache(msg.Req, msg.Reply) {
		return
	}
	ap := newApprovalPrompt(msg.Req, msg.Reply)
	ap.subagent = msg.Req.SessionID != m.mainID
	m.showPrompt(queuedPrompt{approval: ap})
	m.setActivity(msg.Req.SessionID, "Waiting for approval")
}

func (m *Model) handleApprovalKey(msg tea.KeyPressMsg) tea.Cmd {
	ap := m.activeApproval
	if ap.low && msg.String() != "esc" {
		return nil
	}
	if ap.sudoStage {
		return m.handleSudoPasswordKey(msg)
	}

	if ap.steering {
		switch msg.String() {
		case "enter":
			steer := strings.TrimSpace(ap.steerInput.Value())
			if steer == "" {
				return nil
			}
			return m.resolveApproval(guard.ApprovalDecision{
				Outcome:      guard.DenySteer,
				SteerMessage: steer,
			})
		case "esc":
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
			everyURL := ap.req.Tool == "web_fetch" && ap.patternInput.Value() == ""
			rule, warn, err := guard.NormalizeRule(ap.req.Tool, ap.patternInput.Value())
			if err != nil && !everyURL {
				ap.patternErr = err.Error()
				return nil
			}
			if ap.req.Tool == "shell" {
				ap.patternWarn = warn
			} else {
				ap.patternInput.SetValue(rule)
			}
			ap.patternErr = ""
			ap.pattern = ap.patternInput.Value()
			ap.everyURL = everyURL
			ap.editing = false
			ap.patternInput.Blur()
			return nil
		case "esc":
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
	case key == "left" || key == "right":
		ap.patternErr = ""
		ap.moveColumn(key == "right")
	case key == "enter":
		return m.chooseApprovalOption(ap.selected)
	case key == "esc":
		return m.resolveApproval(guard.ApprovalDecision{Outcome: guard.Deny})
	case r >= '1' && r <= '5':
		return m.chooseApprovalOption(int(r - '1'))
	case r == 'v' || r == 'V':
		ap.expandedSummary = !ap.expandedSummary
	case r == 'e' && ap.canEditRule():
		ap.editing = true
		ap.patternInput.SetValue(ap.pattern)
		ap.patternInput.Focus()
		ap.patternInput.CursorEnd()
	}
	return nil
}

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

func (m *Model) scrollApprovalSummary(msg tea.KeyPressMsg) bool {
	ap, key := m.activeApproval, msg.String()
	return ap.scroll.handleKey(key) || ap.ruleScroll.handleKey(key)
}

func (m *Model) scrollApprovalPage(msg tea.KeyPressMsg) bool {
	key := msg.String()
	if key != "pgup" && key != "pgdown" {
		return false
	}
	m.scrollPage(key == "pgdown")
	return true
}

func (m *Model) allowApproval(outcome guard.ApprovalOutcome) tea.Cmd {
	ap := m.activeApproval
	if outcome == guard.AllowAlways {
		if _, reason := ap.alwaysOff(); reason != "" {
			ap.patternErr = "Allow always is " + reason
			return nil
		}
	}
	if outcome == guard.AllowAlways && ap.req.Tool == "shell" {
		if _, err := guard.NormalizePattern(ap.pattern); err != nil {
			ap.patternErr = err.Error()
			return nil
		}
	}
	if outcome == guard.AllowAlways && ap.req.Tool == "web_fetch" && ap.pattern == "" && !ap.everyURL {
		ap.patternErr = "there is no host to save. Press e to type one"
		return nil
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

func (m *Model) addNotice(sessionID, text string) {
	sv := m.sessions[sessionID]
	if sv == nil {
		return
	}
	sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindNotice, Text: sanitizeText(text)})
	if sessionID == m.focused {
		m.rebuildViewport()
	}
}

func sudoRejected(output string) bool {
	return strings.Contains(output, tools.SudoPreauthFailedMarker) ||
		strings.Contains(output, "Sorry, try again") ||
		strings.Contains(output, "incorrect password attempt")
}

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

func (m *Model) buildApprovalDecision(outcome guard.ApprovalOutcome) guard.ApprovalDecision {
	dec := guard.ApprovalDecision{Outcome: outcome}
	if m.activeApproval.needsSudo {
		dec.SudoPassword = m.activeApproval.passwordInput.Value()
	}
	if outcome == guard.AllowAlways {
		dec.SavedPattern = m.activeApproval.pattern
		dec.EveryURL = m.activeApproval.everyURL
	}
	return dec
}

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
	return m.spinnerTickCmd()
}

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

func (m *Model) replyFromCache(req guard.ApprovalRequest, reply chan guard.ApprovalDecision) bool {
	if !req.PasswordOnly || !m.settings.CacheSudoPassword || m.sudoPasswordCache == "" {
		return false
	}
	m.addNotice(req.SessionID, "Using cached sudo password")
	reply <- guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: m.sudoPasswordCache}
	return true
}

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

func (m *Model) notificationLine() string {
	if n := len(m.promptQueue); n > 0 && !m.promptOpen() {
		return fmt.Sprintf("! %d tool call(s) waiting for you", n)
	}
	return m.contextNotice()
}

func (m *Model) contextNotice() string {
	sv := m.sessions[m.mainID]
	if sv == nil || m.viewer != nil {
		return ""
	}
	ratio := float64(sv.Usage.Total()) / float64(m.contextWindow)
	warn := cmp.Or(m.settings.ContextWarnPct, config.DefaultContextWarnPct)
	crit := cmp.Or(m.settings.ContextCritPct, config.DefaultContextCritPct)
	switch {
	case ratio >= crit:
		return "Context near limit -- next turn may fail or truncate."
	case ratio >= warn:
		return fmt.Sprintf("Context %d%% full -- consider /new or /resume into a fresh session.", int(math.Round(warn*100)))
	}
	return ""
}
