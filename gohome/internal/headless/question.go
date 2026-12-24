package headless

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type questionRequestLine struct {
	Type      string           `json:"type"`
	ID        string           `json:"id"`
	SessionID string           `json:"session_id"`
	Questions []tools.Question `json:"questions"`
}

// AskUser implements tools.Asker for the ask policy. It writes a
// question_request line and waits for the matching question_response. An
// answer that does not fit the questions gets a warning, and it keeps
// waiting.
func (f *Frontend) AskUser(ctx context.Context, req tools.QuestionRequest) ([]tools.Answer, error) {
	if f.reader == nil {
		return nil, errors.New("headless: questions need JSONL input")
	}
	data, err := json.Marshal(questionRequestLine{
		Type:      "question_request",
		ID:        req.ToolUseID,
		SessionID: req.SessionID,
		Questions: req.Questions,
	})
	if err != nil {
		return nil, fmt.Errorf("headless: encode question request: %w", err)
	}
	f.writeLine(data)

	for {
		msg, err := f.awaitResponse(ctx, "question", req.ToolUseID)
		if err != nil {
			return nil, err
		}
		switch msg.Decision {
		case "":
			answers, err := CheckAnswers(req.Questions, msg.Answers)
			if err == nil {
				return answers, nil
			}
			f.emitWarning("question response: " + err.Error())
		case "deny_stop":
			return nil, tools.ErrStopRun
		default:
			f.emitWarning(fmt.Sprintf("unknown question decision: %q", msg.Decision))
		}
	}
}

// lineBreaks puts a text on one line. The result for the model has one line
// per answer.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// CheckAnswers returns answers with the chosen options in the order of the
// question, or an error when they do not fit the questions.
func CheckAnswers(questions []tools.Question, answers []tools.Answer) ([]tools.Answer, error) {
	if len(answers) != len(questions) {
		return nil, fmt.Errorf("got %d answers for %d questions", len(answers), len(questions))
	}
	out := make([]tools.Answer, len(answers))
	for i, a := range answers {
		out[i].Text = lineBreaks.Replace(strings.TrimSpace(a.Text))
		for _, o := range questions[i].Options {
			if slices.Contains(a.Selected, o.Label) {
				out[i].Selected = append(out[i].Selected, o.Label)
			}
		}
		for _, s := range a.Selected {
			if !slices.Contains(out[i].Selected, s) {
				return nil, fmt.Errorf("answers[%d]: unknown option %q", i, s)
			}
		}
		n := len(out[i].Selected)
		if out[i].Text != "" {
			n++
		}
		if n > 1 && !questions[i].Multiple {
			return nil, fmt.Errorf("answers[%d]: only one answer is allowed", i)
		}
	}
	return out, nil
}
