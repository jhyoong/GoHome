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
	m.openPrompt(p)
}

func (m *Model) openPrompt(p queuedPrompt) {
	if p.approval != nil {
		m.showApproval(p.approval)
	}
	m.activeQuestion = p.question
}

// handleQuestionReq shows the questions of a question call, or queues them.
func (m *Model) handleQuestionReq(msg QuestionReqMsg) {
	m.showPrompt(queuedPrompt{question: newQuestionPrompt(msg.Req, msg.Reply)})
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
