package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// Limits of one question call. Six options plus the row for the user's own
// answer fit the number keys.
const (
	maxQuestions       = 4
	maxQuestionOptions = 6
)

// QuestionOption is one choice of a question.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Question is one question for the user. Without options it is text only.
type Question struct {
	Label    string           `json:"label"`
	Question string           `json:"question"`
	Options  []QuestionOption `json:"options"`
	Multiple bool             `json:"multiple"`
}

// Answer is the user's answer to one question: labels of the chosen options,
// and the text the user typed. Both empty means no answer.
type Answer struct {
	Selected []string `json:"selected"`
	Text     string   `json:"text"`
}

// QuestionRequest is one question call shown to the user.
type QuestionRequest struct {
	SessionID string
	ToolUseID string
	Questions []Question
}

// Asker asks the user the questions of req and blocks until they are
// answered. It returns one answer per question, ErrStopRun when the user
// dismissed them, or ErrParked when nobody can answer now. No answers and no
// error leave the questions to the model.
type Asker interface {
	AskUser(ctx context.Context, req QuestionRequest) ([]Answer, error)
}

// ErrStopRun is returned by a tool when the user chose to stop the run. The
// agent ends the run as after "Deny and stop" (ADR-009).
var ErrStopRun = errors.New("the user stopped the run")

// ErrParked is returned by a tool or an approval request when the call has to
// wait for the user and nobody can answer now. The agent then ends the run at
// this call, and a later gohome process asks again and carries on from it.
var ErrParked = errors.New("parked: the tool call waits for the user")

// QuestionTool asks the user questions and returns the answers. It is
// registered only when there is a user to ask.
type QuestionTool struct {
	Asker Asker
}

func (QuestionTool) Name() string { return "question" }

func (QuestionTool) Description() string {
	return "Ask the user one or more questions and wait for the answers. " +
		"Ask only when the answer changes what you do next and you cannot find it out yourself. " +
		"Put all your questions in one call. " +
		"Make each question understandable on its own: the user may not have seen what led to it. " +
		"Give options when the likely answers are known; leave them out for a free text answer. " +
		"The user can always type their own answer, so do not add an \"Other\" option. " +
		"Do not ask for passwords or other secrets."
}

var questionSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "questions": {
      "type": "array",
      "minItems": 1,
      "maxItems": 4,
      "description": "The questions, 1 to 4",
      "items": {
        "type": "object",
        "properties": {
          "label":    {"type": "string", "description": "Short name of the question, one to three words, different for each question"},
          "question": {"type": "string", "description": "The full question"},
          "options": {
            "type": "array",
            "maxItems": 6,
            "description": "The choices, up to 6. Leave out for a free text answer",
            "items": {
              "type": "object",
              "properties": {
                "label":       {"type": "string", "description": "The choice, a few words"},
                "description": {"type": "string", "description": "One short line on what the choice means"}
              },
              "required": ["label"]
            }
          },
          "multiple": {"type": "boolean", "description": "true to let the user pick more than one option. Default false"}
        },
        "required": ["label", "question"]
      }
    }
  },
  "required": ["questions"]
}`)

func (QuestionTool) InputSchema() json.RawMessage { return questionSchema }

// Execute asks the user and returns one line per question. When the user
// stops the run, it returns the result together with ErrStopRun. A question that
// has to wait for the user returns ErrParked and no result.
func (t QuestionTool) Execute(ctx context.Context, in json.RawMessage) (Result, error) {
	qs, err := ParseQuestions(in)
	if err != nil {
		return Result{IsError: true, Content: "question: " + err.Error()}, nil
	}
	answers, err := t.Asker.AskUser(ctx, QuestionRequest{
		SessionID: SessionIDFrom(ctx),
		ToolUseID: ToolUseIDFrom(ctx),
		Questions: qs,
	})
	if errors.Is(err, ErrStopRun) {
		return Result{IsError: true, Content: "The user dismissed the questions and stopped the run."}, ErrStopRun
	}
	if errors.Is(err, ErrParked) {
		return Result{}, err
	}
	if err != nil {
		return Result{IsError: true, Content: "question: " + err.Error()}, nil
	}
	lines := make([]string, len(qs))
	for i, q := range qs {
		text := ""
		if i < len(answers) {
			text = FormatAnswer(answers[i])
		}
		if text == "" {
			text = "(no answer: use your own judgement)"
		}
		lines[i] = q.Label + ": " + text
	}
	return Result{Content: strings.Join(lines, "\n")}, nil
}

// FormatAnswer returns the chosen options, then the typed text, separated by
// commas. It returns "" when there is no answer.
func FormatAnswer(a Answer) string {
	parts := a.Selected
	if text := strings.TrimSpace(a.Text); text != "" {
		parts = append(parts[:len(parts):len(parts)], text)
	}
	return strings.Join(parts, ", ")
}

// QuestionSummary describes a question call in a few words: the question, or
// the labels when there are several.
func QuestionSummary(in json.RawMessage) string {
	qs, err := ParseQuestions(in)
	if err != nil {
		return "question"
	}
	if len(qs) == 1 {
		return qs[0].Question
	}
	labels := make([]string, len(qs))
	for i, q := range qs {
		labels[i] = q.Label
	}
	return strings.Join(labels, ", ")
}

// ParseQuestions reads and checks the input of a question call. Errors name
// the field, so the model can correct the call. Labels and descriptions are
// put on one line.
func ParseQuestions(in json.RawMessage) ([]Question, error) {
	var input struct {
		Questions []json.RawMessage `json:"questions"`
	}
	if err := decodeAt("", in, &input); err != nil {
		return nil, err
	}
	if n := len(input.Questions); n < 1 || n > maxQuestions {
		return nil, fmt.Errorf("questions must have 1 to %d entries, got %d", maxQuestions, n)
	}
	out := make([]Question, len(input.Questions))
	seen := map[string]bool{}
	for i, raw := range input.Questions {
		path := fmt.Sprintf("questions[%d]", i)
		q, err := parseQuestion(path, raw)
		if err != nil {
			return nil, err
		}
		if err := checkLabel(path, q.Label, seen); err != nil {
			return nil, err
		}
		out[i] = q
	}
	return out, nil
}

func parseQuestion(path string, raw json.RawMessage) (Question, error) {
	var input struct {
		Label    string            `json:"label"`
		Question string            `json:"question"`
		Options  []json.RawMessage `json:"options"`
		Multiple bool              `json:"multiple"`
	}
	if err := decodeAt(path, raw, &input); err != nil {
		return Question{}, err
	}
	q := Question{
		Label:    oneLine(input.Label),
		Question: strings.TrimSpace(input.Question),
		Options:  make([]QuestionOption, len(input.Options)),
		Multiple: input.Multiple && len(input.Options) > 0,
	}
	if q.Question == "" {
		return Question{}, fmt.Errorf("%s.question must not be blank", path)
	}
	if n := len(input.Options); n > maxQuestionOptions {
		return Question{}, fmt.Errorf("%s.options must have at most %d entries, got %d", path, maxQuestionOptions, n)
	}
	seen := map[string]bool{}
	for i, rawOpt := range input.Options {
		optPath := fmt.Sprintf("%s.options[%d]", path, i)
		var o QuestionOption
		if err := decodeAt(optPath, rawOpt, &o); err != nil {
			return Question{}, err
		}
		o.Label, o.Description = oneLine(o.Label), oneLine(o.Description)
		if err := checkLabel(optPath, o.Label, seen); err != nil {
			return Question{}, err
		}
		q.Options[i] = o
	}
	return q, nil
}

// checkLabel refuses a blank label and one already in seen, and adds it.
func checkLabel(path, label string, seen map[string]bool) error {
	if label == "" {
		return fmt.Errorf("%s.label must not be blank", path)
	}
	if seen[label] {
		return fmt.Errorf("%s.label %q is used twice", path, label)
	}
	seen[label] = true
	return nil
}

// oneLine replaces each run of white space with one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// decodeAt decodes raw into v. An error about a wrong type names the field
// below path and the type it must have.
func decodeAt(path string, raw json.RawMessage, v any) error {
	err := json.Unmarshal(raw, v)
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		field := strings.Trim(path+"."+te.Field, ".")
		if field == "" {
			field = "the input"
		}
		want := "a string"
		switch te.Type.Kind() {
		case reflect.Struct:
			want = "an object"
		case reflect.Slice:
			want = "an array"
		case reflect.Bool:
			want = "true or false"
		}
		return fmt.Errorf("%s must be %s, not %s", field, want, te.Value)
	}
	if err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}
