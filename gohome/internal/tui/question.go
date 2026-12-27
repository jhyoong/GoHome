package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type QuestionReqMsg struct {
	req   tools.QuestionRequest
	reply chan QuestionReply
}

func newQuestionReq(req tools.QuestionRequest) QuestionReqMsg {
	return QuestionReqMsg{req: req, reply: make(chan QuestionReply, 1)}
}

type QuestionReply struct {
	Answers []tools.Answer
	Stop    bool
}

type questionPrompt struct {
	req   tools.QuestionRequest
	reply chan QuestionReply
	tabs  []*questionTab
	cur   int

	scroll scrollState
	follow bool

	subagent bool
	parked   bool
}

type questionTab struct {
	q      tools.Question
	chosen []bool
	input  textinput.Model
	marker int
}

func newQuestionPrompt(req tools.QuestionRequest, reply chan QuestionReply) *questionPrompt {
	q := &questionPrompt{req: req, reply: reply, follow: true}
	for _, question := range req.Questions {
		in := textinput.New()
		in.SetStyles(inputStyles())
		in.Prompt = ""
		if len(question.Options) > 0 {
			in.Placeholder = ownAnswerLabel
		}
		q.tabs = append(q.tabs, &questionTab{q: question, chosen: make([]bool, len(question.Options)), input: in})
	}
	q.open(0)
	return q
}

func (t *questionTab) onOwnRow() bool { return t.marker == len(t.q.Options) }

func (t *questionTab) mark(i int) tea.Cmd {
	t.marker = i
	if t.onOwnRow() {
		return t.input.Focus()
	}
	t.input.Blur()
	return nil
}

func (t *questionTab) text() string { return strings.TrimSpace(t.input.Value()) }

func (t *questionTab) answer() tools.Answer {
	a := tools.Answer{Text: t.text()}
	for i, on := range t.chosen {
		if on {
			a.Selected = append(a.Selected, t.q.Options[i].Label)
		}
	}
	return a
}

func (t *questionTab) pick(i int) {
	if t.q.Multiple {
		t.chosen[i] = !t.chosen[i]
		return
	}
	clear(t.chosen)
	t.chosen[i] = true
	t.input.SetValue("")
}

func (t *questionTab) edit(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	t.input, cmd = t.input.Update(msg)
	if !t.q.Multiple && t.text() != "" {
		clear(t.chosen)
	}
	return cmd
}

func (q *questionPrompt) tab() *questionTab {
	if q.cur < len(q.tabs) {
		return q.tabs[q.cur]
	}
	return nil
}

func (q *questionPrompt) open(i int) tea.Cmd {
	q.cur, q.scroll.pos = i, 0
	t := q.tab()
	if t == nil {
		return nil
	}
	row := t.marker
	if c := slices.Index(t.chosen, true); c >= 0 {
		row = c
	} else if t.text() != "" {
		row = len(t.q.Options)
	}
	return t.mark(row)
}

func (q *questionPrompt) next() (*QuestionReply, tea.Cmd) {
	if len(q.tabs) == 1 {
		return q.send(), nil
	}
	return nil, q.open(q.cur + 1)
}

func (q *questionPrompt) send() *QuestionReply {
	r := &QuestionReply{}
	for _, t := range q.tabs {
		r.Answers = append(r.Answers, t.answer())
	}
	return r
}

func (q *questionPrompt) handleKey(msg tea.KeyPressMsg) (done *QuestionReply, handled bool, cmd tea.Cmd) {
	key := msg.String()
	switch key {
	case "pgup", "pgdown":
		if !q.scroll.handleKey(key) {
			return nil, false, nil
		}
		q.follow = false
		return nil, true, nil
	case "esc":
		return &QuestionReply{Stop: true}, true, nil
	}
	q.follow = true
	switch key {
	case "tab":
		if len(q.tabs) > 1 && q.cur < len(q.tabs) {
			cmd = q.open(q.cur + 1)
		}
		return nil, true, cmd
	case "shift+tab":
		if q.cur > 0 {
			cmd = q.open(q.cur - 1)
		}
		return nil, true, cmd
	}

	t := q.tab()
	if t == nil {
		if key == "enter" {
			done = q.send()
		}
		return done, true, nil
	}
	done, cmd = q.handleTabKey(t, msg)
	return done, true, cmd
}

func (q *questionPrompt) handleTabKey(t *questionTab, msg tea.KeyPressMsg) (*QuestionReply, tea.Cmd) {
	key := msg.String()
	switch key {
	case "up":
		return nil, t.mark(max(t.marker-1, 0))
	case "down":
		return nil, t.mark(min(t.marker+1, len(t.q.Options)))
	}
	if t.onOwnRow() {
		if key != "enter" {
			return nil, t.edit(msg)
		}
		if !t.q.Multiple && t.text() == "" {
			clear(t.chosen)
		}
		return q.next()
	}
	r := keyRune(msg)
	switch {
	case key == "enter":
		if !t.q.Multiple {
			t.pick(t.marker)
		}
		return q.next()
	case r == ' ' && t.q.Multiple:
		t.pick(t.marker)
	case r >= '1' && int(r-'1') <= len(t.q.Options):
		cmd := t.mark(int(r - '1'))
		if t.onOwnRow() {
			return nil, cmd
		}
		t.pick(t.marker)
		if !t.q.Multiple {
			return q.next()
		}
	}
	return nil, nil
}

func (q *questionPrompt) handlePaste(msg tea.PasteMsg) tea.Cmd {
	if t := q.tab(); t != nil && t.onOwnRow() {
		q.follow = true
		return t.edit(msg)
	}
	return nil
}
