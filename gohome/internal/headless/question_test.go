package headless

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

func questionReq() tools.QuestionRequest {
	return tools.QuestionRequest{SessionID: "s1", ToolUseID: "tu1", Questions: []tools.Question{
		{Label: "Database", Question: "Which?", Options: []tools.QuestionOption{{Label: "SQLite", Description: "One file"}, {Label: "Postgres"}}},
		{Label: "Name", Question: "What name?", Options: []tools.QuestionOption{}},
	}}
}

const goodAnswer = `{"type":"question_response","id":"tu1","answers":[{"selected":["SQLite"],"text":""},{"text":"users"}]}` + "\n"

func TestAskUser_RoundTrip(t *testing.T) {
	var out bytes.Buffer
	got, err := askFrontend(goodAnswer, &out, Options{}).AskUser(context.Background(), questionReq())
	if err != nil {
		t.Fatal(err)
	}
	want := []tools.Answer{{Selected: []string{"SQLite"}}, {Text: "users"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %+v, want %+v", got, want)
	}
	wantLine := `{"type":"question_request","id":"tu1","session_id":"s1","questions":[` +
		`{"label":"Database","question":"Which?","options":[{"label":"SQLite","description":"One file"},{"label":"Postgres","description":""}],"multiple":false},` +
		`{"label":"Name","question":"What name?","options":[],"multiple":false}]}` + "\n"
	if out.String() != wantLine {
		t.Errorf("request = %s\nwant      %s", out.String(), wantLine)
	}
}

func TestAskUser_WarnsAndWaits(t *testing.T) {
	answers := func(first string) string {
		return `{"type":"question_response","id":"tu1","answers":[` + first + `,{"text":"users"}]}`
	}
	cases := map[string]struct{ line, warning string }{
		"wrong id":           {strings.Replace(strings.TrimSpace(goodAnswer), "tu1", "other", 1), `id "other" does not match`},
		"too few answers":    {`{"type":"question_response","id":"tu1","answers":[{"text":"x"}]}`, "got 1 answers for 2 questions"},
		"unknown option":     {answers(`{"selected":["MySQL"]}`), `answers[0]: unknown option "MySQL"`},
		"two on pick one":    {answers(`{"selected":["SQLite","Postgres"]}`), "answers[0]: only one answer is allowed"},
		"option and text":    {answers(`{"selected":["SQLite"],"text":"x"}`), "answers[0]: only one answer is allowed"},
		"unknown decision":   {`{"type":"question_response","id":"tu1","decision":"maybe"}`, `unknown question decision: "maybe"`},
		"approval in place":  {`{"type":"approval_response","id":"tu1","decision":"allow"}`, `unknown input type: "approval_response"`},
		"answers wrong type": {`{"type":"question_response","id":"tu1","answers":"SQLite"}`, "invalid input"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			got, err := askFrontend(c.line+"\n"+goodAnswer, &out, Options{}).AskUser(context.Background(), questionReq())
			if err != nil || len(got) != 2 {
				t.Fatalf("answers = %+v, err = %v", got, err)
			}
			lines := outputLines(t, &out)
			if countType(lines, "warning") != 1 {
				t.Fatalf("want one warning, got %s", out.String())
			}
			if msg, _ := lines[1]["message"].(string); !strings.Contains(msg, c.warning) {
				t.Errorf("warning = %q, want it to contain %q", msg, c.warning)
			}
		})
	}
}

func TestAskUser_PickAnyTakesOptionsAndText(t *testing.T) {
	var out bytes.Buffer
	req := questionReq()
	req.Questions = req.Questions[:1]
	req.Questions[0].Multiple = true
	line := `{"type":"question_response","id":"tu1","answers":[{"selected":["SQLite","Postgres"],"text":"both"}]}` + "\n"
	got, err := askFrontend(line, &out, Options{}).AskUser(context.Background(), req)
	if err != nil || len(got) != 1 || len(got[0].Selected) != 2 || got[0].Text != "both" {
		t.Errorf("answers = %+v, err = %v", got, err)
	}
}

func TestAskUser_Interleaving(t *testing.T) {
	t.Run("user message is queued", func(t *testing.T) {
		var out bytes.Buffer
		fe := askFrontend(`{"type":"user_message","content":"later"}`+"\n"+goodAnswer, &out, Options{})
		if _, err := fe.AskUser(context.Background(), questionReq()); err != nil {
			t.Fatal(err)
		}
		if msg, err := fe.AwaitUserInput(context.Background()); err != nil || msg.Text != "later" {
			t.Errorf("AwaitUserInput = %q, %v; want later", msg.Text, err)
		}
	})
	t.Run("deny_stop", func(t *testing.T) {
		var out bytes.Buffer
		fe := askFrontend(`{"type":"question_response","id":"tu1","decision":"deny_stop"}`+"\n", &out, Options{})
		if _, err := fe.AskUser(context.Background(), questionReq()); !errors.Is(err, tools.ErrStopRun) {
			t.Errorf("err = %v, want ErrStopRun", err)
		}
		if fe.RefusedCount() != 0 {
			t.Errorf("RefusedCount = %d, want 0", fe.RefusedCount())
		}
	})
	t.Run("exit", func(t *testing.T) {
		var out bytes.Buffer
		fe := askFrontend(`{"type":"exit"}`+"\n", &out, Options{})
		cancelled := false
		fe.SetCancel(func() { cancelled = true })
		if _, err := fe.AskUser(context.Background(), questionReq()); err == nil || !cancelled {
			t.Errorf("err = %v, cancelled = %v; want an error and a cancel", err, cancelled)
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		var out bytes.Buffer
		r, w := io.Pipe()
		defer func() { _ = w.Close() }()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		fe := NewInteractiveFrontend(r, &out, Options{Policy: PolicyAsk})
		if _, err := fe.AskUser(ctx, questionReq()); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})
}

// A line break in one answer would make it look like two in the result.
func TestCheckAnswers_TextIsOneLine(t *testing.T) {
	got, err := CheckAnswers([]tools.Question{{Question: "q", Label: "l"}}, []tools.Answer{{Text: " a\r\nb\nc\rd\n"}})
	if err != nil || len(got) != 1 || got[0].Text != "a b c d" {
		t.Errorf("answers = %+v, %v; want one line", got, err)
	}
}
