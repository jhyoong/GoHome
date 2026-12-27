package tui

import (
	"context"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func (m *Model) SetClipboardReader(r func(context.Context) (clip.Content, error)) {
	m.readClipboard = r
}

func (m *Model) SetClipboardWriter(w func(context.Context, string) error) { m.copyText = w }

func (m *Model) SetNowForTest(now func() time.Time) { m.now = now }

func (m *Model) Focused() string { return m.focused }

func (m *Model) Sessions() map[string]*SessionView { return m.sessions }

func (m *Model) MouseEnabled() bool { return m.mouseEnabled }

func (m *Model) Yolo() bool { return m.yolo }

func (m *Model) StatusMsg() string { return m.statusText() }

func (m *Model) OpenTokensOverlay() { m.handleSlashCommand("/tokens") }

func (m *Model) AddTimelineEntry(sessionID string, e TimelineEntry) {
	sv := m.sessions[sessionID]
	if sv == nil {
		return
	}
	if e.Kind == KindNotice {
		e.Text = sanitizeText(e.Text)
	}
	sv.Timeline = append(sv.Timeline, e)
	if sessionID == m.focused {
		m.chat.ScrollToBottom()
		m.rebuildViewport()
	}
}

func (m *Model) LoadResumedSession(id string, history []common.Message, children []*session.Session) {
	m.loadSessionViews(id, history, children, false)
	m.focusLastEntry(id)
}

func (m *Model) SetPendingMessages(msgs []string) {
	m.pendingMessages = nil
	for _, text := range msgs {
		m.queueMessage(text)
	}
}

func (m *Model) queuedTexts() []string { return textsOf(m.pendingMessages) }

func (m *Model) ShowHelp() bool {
	_, ok := m.activeModal.(*HelpOverlay)
	return ok
}

func (m *Model) StartRunForTest() {
	if !m.runActive() {
		m.startRun(agent.UserInput{})
	}
}

func (m *Model) OpenHelpOverlay() { m.openHelpOverlay() }

func (f *Frontend) InputCh() chan agent.UserInput { return f.input }

func (m *Model) EditorValue() string { return m.editor.Value() }

func (m *Model) Cursor() int { return m.cursor }

func (m *Model) SetCursor(i int) { m.cursor = i }

func ApprovalReqOn(req guard.ApprovalRequest, reply chan guard.ApprovalDecision) ApprovalReqMsg {
	msg := newApprovalReq(req)
	msg.reply = reply
	return msg
}

func QuestionReqOn(req tools.QuestionRequest, reply chan QuestionReply) QuestionReqMsg {
	msg := newQuestionReq(req)
	msg.reply = reply
	return msg
}

var NewAgentEvent = newAgentEvent
