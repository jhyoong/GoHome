package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// QuestionReqMsg is sent by Frontend.AskUser into the Bubble Tea loop. The
// reply channel must be buffered (cap >= 1) so replying never blocks Update.
type QuestionReqMsg struct {
	Req   tools.QuestionRequest
	Reply chan QuestionReply
}

// QuestionReply is the user's reply to a question prompt: one answer per
// question, or Stop when the user dismissed it.
type QuestionReply struct {
	Answers []tools.Answer
	Stop    bool
}

// questionPrompt holds the UI state of one question call. Several questions
// are shown as tabs, with a Send tab after the last one.
type questionPrompt struct {
	req   tools.QuestionRequest
	reply chan QuestionReply
	tabs  []*questionTab
	cur   int // the open tab; len(tabs) is the Send tab

	// scroll is the first visible body line when the body does not fit.
	// follow keeps the marked row in view; PgUp/PgDn turn it off until the
	// next other key. scrollMax and scrollWin are set at render time;
	// scrollMax 0 means everything fits.
	scroll, scrollMax, scrollWin int
	follow                       bool

	subagent bool // asked by a subagent, so Esc stops only that one
	parked   bool // see approvalPrompt.parked
}

// questionTab is one question and its answer so far. There is no separate
// draft: what it holds is the answer.
type questionTab struct {
	q      tools.Question
	chosen []bool // per option
	input  textinput.Model
	marker int // marked row; len(q.Options) is the row for the own answer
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

// onOwnRow reports whether the marker is on the row for the own answer. A
// question without options has only that row.
func (t *questionTab) onOwnRow() bool { return t.marker == len(t.q.Options) }

// mark moves the marker to row i. The text field has the focus while its row
// is marked.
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

// pick chooses option i, or toggles it when several may be picked.
func (t *questionTab) pick(i int) {
	if t.q.Multiple {
		t.chosen[i] = !t.chosen[i]
		return
	}
	clear(t.chosen)
	t.chosen[i] = true
	t.input.SetValue("")
}

// edit sends msg to the text field. A pick-one question holds an option or a
// text, so text that is not blank clears the option.
func (t *questionTab) edit(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	t.input, cmd = t.input.Update(msg)
	if !t.q.Multiple && t.text() != "" {
		clear(t.chosen)
	}
	return cmd
}

// tab returns the open question, or nil on the Send tab.
func (q *questionPrompt) tab() *questionTab {
	if q.cur < len(q.tabs) {
		return q.tabs[q.cur]
	}
	return nil
}

// open shows tab i, with the marker on its answer if it has one.
func (q *questionPrompt) open(i int) tea.Cmd {
	q.cur, q.scroll = i, 0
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

// next goes on to the next tab, or sends the answer of a single question.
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

// handleKey handles a key press. done is set when the prompt is finished.
// handled is false only for PgUp/PgDn when everything fits, so that the
// caller can scroll the chat instead.
func (q *questionPrompt) handleKey(msg tea.KeyPressMsg) (done *QuestionReply, handled bool, cmd tea.Cmd) {
	key := msg.String()
	switch key {
	case "pgup", "pgdown":
		if q.scrollMax == 0 {
			return nil, false, nil
		}
		step := max(q.scrollWin-1, 1)
		if key == "pgup" {
			step = -step
		}
		q.scroll = min(max(q.scroll+step, 0), q.scrollMax)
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

// handleTabKey handles the keys that act on the open question.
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

// handlePaste puts pasted text into the text field when it is open.
func (q *questionPrompt) handlePaste(msg tea.PasteMsg) tea.Cmd {
	if t := q.tab(); t != nil && t.onOwnRow() {
		q.follow = true
		return t.edit(msg)
	}
	return nil
}
