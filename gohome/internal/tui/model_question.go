package tui

import tea "charm.land/bubbletea/v2"

type queuedPrompt struct {
	approval *approvalPrompt
	question *questionPrompt
}

func (m *Model) promptOpen() bool { return m.activeApproval != nil || m.activeQuestion != nil }

func (m *Model) showPrompt(p queuedPrompt) {
	if m.promptOpen() || m.backgroundMenuOpen() {
		m.promptQueue = append(m.promptQueue, p)
		return
	}
	if m.now().Sub(m.lastInputAt) < promptGuardDelay {
		m.guardPrompts()
	}
	m.openPrompt(p)
}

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

func (m *Model) parkedPromptOpen() bool {
	return (m.activeApproval != nil && m.activeApproval.parked) || (m.activeQuestion != nil && m.activeQuestion.parked)
}

func (m *Model) parkAgain() tea.Cmd {
	m.slashCB.Park()
	m.detached = true
	return tea.Quit
}

func (m *Model) handleQuestionReq(msg QuestionReqMsg) {
	q := newQuestionPrompt(msg.Req, msg.Reply)
	q.subagent = msg.Req.SessionID != m.mainID
	m.showPrompt(queuedPrompt{question: q})
	m.setActivity(msg.Req.SessionID, "Waiting for your answer")
}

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

func (m *Model) resolveQuestion(r QuestionReply) tea.Cmd {
	q := m.activeQuestion
	q.reply <- r
	m.activeQuestion = nil
	m.promotePrompt()
	if m.promptOpen() || r.Stop {
		return nil
	}
	m.setActivity(q.req.SessionID, "Processing")
	m.spinner.Start("")
	return m.spinnerTickCmd()
}
