package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestParseQuestions(t *testing.T) {
	q := func(label string) string { return fmt.Sprintf(`{"label":%q,"question":"Q?"}`, label) }
	list := func(items ...string) string { return `{"questions":[` + strings.Join(items, ",") + `]}` }
	opts := func(items ...string) string {
		return `{"questions":[{"label":"A","question":"Q?","options":[` + strings.Join(items, ",") + `]}]}`
	}
	o := func(label string) string { return fmt.Sprintf(`{"label":%q}`, label) }

	bad := []struct{ name, in, want string }{
		{"no questions", `{}`, "questions must have 1 to 4 entries, got 0"},
		{"five questions", list(q("a"), q("b"), q("c"), q("d"), q("e")), "questions must have 1 to 4 entries, got 5"},
		{"seven options", opts(o("1"), o("2"), o("3"), o("4"), o("5"), o("6"), o("7")), "questions[0].options must have at most 6 entries, got 7"},
		{"blank label", list(q("a"), q(" \n")), "questions[1].label must not be blank"},
		{"blank question", `{"questions":[{"label":"A","question":" "}]}`, "questions[0].question must not be blank"},
		{"blank option label", opts(o("x"), o("")), "questions[0].options[1].label must not be blank"},
		{"duplicate labels", list(q("a"), q("a ")), `questions[1].label "a" is used twice`},
		{"duplicate options", opts(o("x"), o("x")), `questions[0].options[1].label "x" is used twice`},
		{"options as strings", opts(`"SQLite"`), "questions[0].options[0] must be an object, not string"},
		{"questions as a string", `{"questions":"[{}]"}`, "questions must be an array, not string"},
		{"multiple as a string", `{"questions":[{"label":"A","question":"Q?","multiple":"yes"}]}`, "questions[0].multiple must be true or false, not string"},
		{"invalid JSON", `{"questions":`, "invalid JSON"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseQuestions(json.RawMessage(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}

	t.Run("valid", func(t *testing.T) {
		got, err := ParseQuestions(json.RawMessage(`{"questions":[
			{"label":"Data\nbase","question":"Which?\nPick.","multiple":true,"options":[{"label":"SQL\nite","description":"One\nfile"}]},
			{"label":"Name","question":"What?","multiple":true}]}`))
		if err != nil {
			t.Fatal(err)
		}
		want := []Question{
			{Label: "Data base", Question: "Which?\nPick.", Multiple: true, Options: []QuestionOption{{Label: "SQL ite", Description: "One file"}}},
			{Label: "Name", Question: "What?", Options: []QuestionOption{}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
	})
}

type fakeAsker struct {
	answers []Answer
	err     error
	calls   int
	req     QuestionRequest
}

func (f *fakeAsker) AskUser(_ context.Context, req QuestionRequest) ([]Answer, error) {
	f.calls++
	f.req = req
	return f.answers, f.err
}

const twoQuestions = `{"questions":[
	{"label":"Auth","question":"Which login?","multiple":true,"options":[{"label":"Password"},{"label":"OAuth"}]},
	{"label":"Table name","question":"What name?"}]}`

func TestQuestionTool_Execute(t *testing.T) {
	ctx := WithSessionID(WithToolUseID(context.Background(), "tu1"), "s1")

	t.Run("answers", func(t *testing.T) {
		fa := &fakeAsker{answers: []Answer{{Selected: []string{"Password", "OAuth"}, Text: "a passkey"}, {Text: "  "}}}
		res, err := QuestionTool{Asker: fa}.Execute(ctx, json.RawMessage(twoQuestions))
		if err != nil || res.IsError {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
		want := "Auth: Password, OAuth, a passkey\nTable name: (no answer: use your own judgement)"
		if res.Content != want {
			t.Errorf("content = %q, want %q", res.Content, want)
		}
		if fa.req.SessionID != "s1" || fa.req.ToolUseID != "tu1" || len(fa.req.Questions) != 2 {
			t.Errorf("request = %+v", fa.req)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		fa := &fakeAsker{}
		res, err := QuestionTool{Asker: fa}.Execute(ctx, json.RawMessage(`{"questions":[]}`))
		if err != nil || !res.IsError || !strings.HasPrefix(res.Content, "question: questions must have") {
			t.Errorf("res = %+v, err = %v", res, err)
		}
		if fa.calls != 0 {
			t.Error("the user was asked")
		}
	})

	t.Run("stopped", func(t *testing.T) {
		res, err := QuestionTool{Asker: &fakeAsker{err: ErrStopRun}}.Execute(ctx, json.RawMessage(twoQuestions))
		if !errors.Is(err, ErrStopRun) {
			t.Errorf("err = %v, want ErrStopRun", err)
		}
		if !res.IsError || res.Content != "The user dismissed the questions and stopped the run." {
			t.Errorf("res = %+v", res)
		}
	})

	t.Run("other error", func(t *testing.T) {
		res, err := QuestionTool{Asker: &fakeAsker{err: errors.New("boom")}}.Execute(ctx, json.RawMessage(twoQuestions))
		if err != nil || !res.IsError || res.Content != "question: boom" {
			t.Errorf("res = %+v, err = %v", res, err)
		}
	})
}

func TestQuestionSummary(t *testing.T) {
	for in, want := range map[string]string{
		`{"questions":[{"label":"A","question":"Which one?"}]}`: "Which one?",
		twoQuestions:        "Auth, Table name",
		`{"questions":"x"}`: "question",
	} {
		if got := QuestionSummary(json.RawMessage(in)); got != want {
			t.Errorf("QuestionSummary(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestQuestionTool_ParkedHasNoResult(t *testing.T) {
	res, err := QuestionTool{Asker: &fakeAsker{err: ErrParked}}.Execute(context.Background(), json.RawMessage(twoQuestions))
	if !errors.Is(err, ErrParked) || res.Content != "" {
		t.Errorf("Execute = %+v, %v; want ErrParked and no result", res, err)
	}
}
