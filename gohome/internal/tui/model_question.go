package tui

import tea "charm.land/bubbletea/v2"

// queuedPrompt is a prompt that waits for the open one to be answered.
// Exactly one field is set.
type queuedPrompt struct {
	approval *approvalPrompt
	question *questionPrompt
}

// promptOpen reports whether an approval or a question is shown.
func (m *Model) promptOpen() bool { return m.activeApproval != nil || m.activeQuestion != nil }

// showPrompt opens p, or queues it while another prompt or the background menu
// is open.
func (m *Model) showPrompt(p queuedPrompt) {
	if m.promptOpen() || m.backgroundMenuOpen() {
		m.promptQueue = append(m.promptQueue, p)
		return
	}
	// The user is typing: the next key is meant for the editor.
	if m.now().Sub(m.lastInputAt) < promptGuardDelay {
		m.guardPrompts()
	}
	m.openPrompt(p)
}

// openPrompt makes p the open prompt. The first prompt of a parked run drops
// early input.
func (m *Model) openPrompt(p queuedPrompt) {
	m.activeApproval, m.activeQuestion = p.approval, p.question
	if m.slashCB.Park != nil && m.parkedCallID != "" {
		if ap := p.approval; ap != nil {
			ap.parked = ap.req.ToolUseID == m.parkedCallID
		} else {
			p.question.parked = p.question.req.ToolUseID == m.parkedCallID
		}
	}
	if m.guardNextPrompt {
		m.guardNextPrompt = false
		m.guardPrompts()
	}
}

// parkedPromptOpen reports whether the open prompt is for the call that the
// resumed session waited at.
func (m *Model) parkedPromptOpen() bool {
	return (m.activeApproval != nil && m.activeApproval.parked) || (m.activeQuestion != nil && m.activeQuestion.parked)
}

// parkAgain leaves the call of the open prompt parked, without an answer, and
// quits.
func (m *Model) parkAgain() tea.Cmd {
	m.slashCB.Park()
	m.detached = true
	return tea.Quit
}

// handleQuestionReq shows the questions of a question call, or queues them.
func (m *Model) handleQuestionReq(msg QuestionReqMsg) {
	q := newQuestionPrompt(msg.Req, msg.Reply)
	q.subagent = msg.Req.SessionID != m.mainID
	m.showPrompt(queuedPrompt{question: q})
	m.setActivity(msg.Req.SessionID, "Waiting for your answer")
}

// handleQuestionKey routes a key press while a question is open.
func (m *Model) handleQuestionKey(msg tea.KeyPressMsg) tea.Cmd {
	done, handled, cmd := m.activeQuestion.handleKey(msg)
	if done != nil {
		return m.resolveQuestion(*done)
	}
	if !handled {
		m.scrollPage(msg.String() == "pgdown")
	}
	return cmd
}

// resolveQuestion sends r to the waiting tool call and shows the next queued
// prompt.
func (m *Model) resolveQuestion(r QuestionReply) tea.Cmd {
	q := m.activeQuestion
	q.reply <- r
	m.activeQuestion = nil
	m.promotePrompt()
	if m.promptOpen() || r.Stop {
		return nil
	}
	m.setActivity(q.req.SessionID, "Processing")
	m.spinner.Start("") // the text comes from the activity
	return m.spinnerTickCmd()
}
