package tui

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

var (
	qDatabase = tools.Question{Label: "Database", Question: "Which database should the cache use?", Options: []tools.QuestionOption{
		{Label: "SQLite", Description: "Single file, no server to run"},
		{Label: "Postgres", Description: "Needs a running server, handles many writers"},
	}}
	qAuth = tools.Question{Label: "Auth", Question: "Which login methods should it support?", Multiple: true, Options: []tools.QuestionOption{
		{Label: "Password", Description: "Stored as a bcrypt hash"},
		{Label: "OAuth", Description: "GitHub and Google"},
		{Label: "Magic link", Description: "Needs an email service"},
	}}
	qTable = tools.Question{Label: "Table name", Question: "What should the sessions table be called?"}
)

func newQ(qs ...tools.Question) *questionPrompt {
	return newQuestionPrompt(tools.QuestionRequest{SessionID: "main", ToolUseID: "t1", Questions: qs}, make(chan QuestionReply, 1))
}

var qKeys = map[string]tea.KeyPressMsg{
	"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown},
	"tab": {Code: tea.KeyTab}, "shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
	"pgup": {Code: tea.KeyPgUp}, "pgdown": {Code: tea.KeyPgDown}, "backspace": {Code: tea.KeyBackspace},
}

func press(t *testing.T, q *questionPrompt, keys ...string) *QuestionReply {
	t.Helper()
	for i, k := range keys {
		msgs := []tea.KeyPressMsg{qKeys[k]}
		if _, ok := qKeys[k]; !ok {
			msgs = nil
			for _, r := range k {
				msgs = append(msgs, tuitest.Text(string(r)))
			}
		}
		for j, msg := range msgs {
			if done, _, _ := q.handleKey(msg); done != nil {
				if i != len(keys)-1 || j != len(msgs)-1 {
					t.Fatalf("closed early at key %q", k)
				}
				return done
			}
		}
	}
	return nil
}

func wantAnswers(t *testing.T, got *QuestionReply, want ...tools.Answer) {
	t.Helper()
	if got == nil || got.Stop || !reflect.DeepEqual(got.Answers, want) {
		t.Errorf("reply = %+v, want answers %+v", got, want)
	}
}

func picked(labels ...string) tools.Answer { return tools.Answer{Selected: labels} }

func typed(s string) tools.Answer { return tools.Answer{Text: s} }

func screen(q *questionPrompt, width, height int) string {
	return StripAnsi(q.render(width, height, "", ""))
}

func TestQuestionKeys_Single(t *testing.T) {
	wantAnswers(t, press(t, newQ(qDatabase), "enter"), picked("SQLite"))
	wantAnswers(t, press(t, newQ(qDatabase), "down", "enter"), picked("Postgres"))
	wantAnswers(t, press(t, newQ(qDatabase), "2"), picked("Postgres"))
	wantAnswers(t, press(t, newQ(qDatabase), "3", "Duck 1 db", "enter"), typed("Duck 1 db"))
	wantAnswers(t, press(t, newQ(qDatabase), "3", "enter"), tools.Answer{})
	wantAnswers(t, press(t, newQ(qTable), "users", "enter"), typed("users"))
	wantAnswers(t, press(t, newQ(qTable), "  ", "enter"), tools.Answer{})
	wantAnswers(t, press(t, newQ(qDatabase), "tab", "enter"), picked("SQLite"))

	for _, keys := range [][]string{{"3"}, {"4"}, {"9"}, {"tab"}, {"x"}} {
		if got := press(t, newQ(qDatabase), keys...); got != nil {
			t.Errorf("keys %v closed the prompt: %+v", keys, got)
		}
	}
	for _, keys := range [][]string{{"esc"}, {"3", "abc", "esc"}} {
		if got := press(t, newQ(qDatabase), keys...); got == nil || !got.Stop {
			t.Errorf("keys %v: reply = %+v, want Stop", keys, got)
		}
	}
}

func TestQuestionKeys_Several(t *testing.T) {
	all := []tools.Question{qDatabase, qTable}
	cases := []struct {
		name string
		keys []string
		want []tools.Answer
	}{
		{"in order", []string{"enter", "users", "enter", "enter"}, []tools.Answer{picked("SQLite"), typed("users")}},
		{"number goes on", []string{"2", "users", "enter", "enter"}, []tools.Answer{picked("Postgres"), typed("users")}},
		{"text left with tab counts", []string{"tab", "users", "tab", "enter"}, []tools.Answer{{}, typed("users")}},
		{"tab stops at the ends", []string{"shift+tab", "1", "tab", "tab", "tab", "enter"}, []tools.Answer{picked("SQLite"), {}}},
		{"typing clears the option", []string{"1", "shift+tab", "3", "DuckDB", "tab", "tab", "enter"}, []tools.Answer{typed("DuckDB"), {}}},
		{"an option clears the text", []string{"3", "DuckDB", "up", "enter", "tab", "enter"}, []tools.Answer{picked("Postgres"), {}}},
		{"empty own answer clears the option", []string{"1", "shift+tab", "3", "enter", "tab", "enter"}, []tools.Answer{{}, {}}},
		{"moving changes nothing", []string{"1", "shift+tab", "down", "tab", "tab", "enter"}, []tools.Answer{picked("SQLite"), {}}},
		{"back on the chosen row", []string{"2", "shift+tab", "enter", "tab", "enter"}, []tools.Answer{picked("Postgres"), {}}},
		{"back on the typed row", []string{"3", "Duck", "enter", "shift+tab", "DB", "enter", "tab", "enter"}, []tools.Answer{typed("DuckDB"), {}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantAnswers(t, press(t, newQ(all...), c.keys...), c.want...)
		})
	}
	if got := press(t, newQ(all...), "enter", "enter"); got != nil {
		t.Errorf("sent before the Send tab: %+v", got)
	}
}

func TestQuestionKeys_PickAny(t *testing.T) {
	wantAnswers(t, press(t, newQ(qAuth), "2", "1", "enter"), picked("Password", "OAuth"))
	wantAnswers(t, press(t, newQ(qAuth), " ", "down", " ", "up", " ", "enter"), picked("OAuth"))
	wantAnswers(t, press(t, newQ(qAuth), "1", "4", "a 2nd key", "enter"), tools.Answer{Selected: []string{"Password"}, Text: "a 2nd key"})
	wantAnswers(t, press(t, newQ(qAuth), "enter"), tools.Answer{})

	q := newQ(qAuth)
	press(t, q, "4", "x")
	if s := screen(q, 80, 0); !strings.Contains(s, "4  [x] ") {
		t.Errorf("own answer not checked:\n%s", s)
	}
	press(t, q, "backspace")
	if s := screen(q, 80, 0); !strings.Contains(s, "4  [ ] ") {
		t.Errorf("own answer still checked:\n%s", s)
	}
}

func TestQuestionPaste(t *testing.T) {
	q := newQ(qDatabase)
	q.handlePaste(tea.PasteMsg{Content: "dropped"})
	press(t, q, "3")
	q.handlePaste(tea.PasteMsg{Content: "two\nlines"})
	wantAnswers(t, press(t, q, "enter"), typed("two lines"))

	q = newQ(qDatabase, qTable)
	press(t, q, "1", "shift+tab", "3")
	q.handlePaste(tea.PasteMsg{Content: "DuckDB"})
	wantAnswers(t, press(t, q, "enter", "tab", "enter"), typed("DuckDB"), tools.Answer{})
}

func box(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	lines[0] = strings.Trim(regexp.MustCompile(` ?━+ ?`).ReplaceAllString(lines[0], "|"), "|")
	return strings.Join(lines, "\n")
}

func plain(q *questionPrompt) string { return box(StripAnsi(q.render(80, 0, "", ""))) }

func TestQuestionRender(t *testing.T) {
	check := func(name string, q *questionPrompt, want string) {
		t.Helper()
		if got := plain(q); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
		}
	}
	check("single", newQ(qDatabase), `Question
  Which database should the cache use?

 › 1  SQLite      Single file, no server to run
   2  Postgres    Needs a running server, handles many writers
   3  Type your own answer

  ↑↓ choose · Enter answer · Esc stop the run`)

	q := newQ(qDatabase)
	press(t, q, "3", "DuckDB")
	check("own answer", q, `Question
  Which database should the cache use?

   1  SQLite      Single file, no server to run
   2  Postgres    Needs a running server, handles many writers
 › 3  DuckDB

  Enter answer · ↑↓ back to the choices · Esc stop the run`)

	q = newQ(qDatabase, qAuth, qTable)
	press(t, q, "1", "1", "2")
	check("pick any", q, `Database ✓   Auth ✓   Table name  Send|2 of 3
  Which login methods should it support?  (pick any)

   1  [x] Password    Stored as a bcrypt hash
 › 2  [x] OAuth       GitHub and Google
   3  [ ] Magic link  Needs an email service
   4  [ ] Type your own answer

  Space toggle · Enter next · Tab switch question · Esc stop the run`)

	press(t, q, "enter", "user_sessions")
	check("text only", q, `Database ✓  Auth ✓   Table name ✓   Send|3 of 3
  What should the sessions table be called?

  > user_sessions

  Enter next · Tab switch question · Esc stop the run`)

	q = newQ(qDatabase, qAuth, qTable)
	press(t, q, "1", "1", "2", "enter", "enter")
	check("review", q, `Database ✓  Auth ✓  Table name   Send `+`
  Database    SQLite
  Auth        Password, OAuth
  Table name  no answer: the model decides

  Enter send answers · Tab change · Esc stop the run`)

	press(t, q, "shift+tab", "shift+tab", "shift+tab", "down")
	if s := plain(q); !strings.Contains(s, "   1  SQLite ✓    Single file") || !strings.Contains(s, " › 2  Postgres ") {
		t.Errorf("the chosen option is not marked:\n%s", s)
	}
	press(t, q, "tab")
	if s := box(StripAnsi(q.render(40, 0, "", ""))); !strings.HasPrefix(s, "Auth|2 of 3\n") {
		t.Errorf("narrow tab row:\n%s", s)
	}

	q = newQ(tools.Question{Label: "A", Question: "Run \x1b[31mthis\u202e?", Options: []tools.QuestionOption{{Label: "o\x07k"}}})
	if s := plain(q); !strings.Contains(s, `Run \x1b[31mthis\u202e?`) || !strings.Contains(s, `o\x07k`) {
		t.Errorf("control characters:\n%s", s)
	}
}

func TestQuestionPanelSource(t *testing.T) {
	s := box(StripAnsi(newQ(qDatabase, qTable).render(80, 0, "◐ Write tests", "+2 waiting")))
	if want := " Database   Table name  Send|◐ Write tests · 1 of 2 · +2 waiting\n"; !strings.HasPrefix(s, want) {
		t.Errorf("title line, want %q:\n%s", want, s)
	}
}

func TestQuestionPanelTabBadge(t *testing.T) {
	q := newQ(qDatabase, qAuth)
	press(t, q, "1")
	top, _, _ := strings.Cut(q.render(80, 0, "", ""), "\n")
	if !strings.Contains(top, tlTheme.PanelBadge.Render(" Auth ")) || strings.Contains(top, tlTheme.PanelBadge.Render(" Database ✓ ")) {
		t.Errorf("title line = %q", top)
	}
}

func TestQuestionRender_Fits(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("a line of the question\n", 30))
	wide := tools.Question{Label: "数据库的名字", Question: "first " + long + " last", Options: []tools.QuestionOption{
		{Label: "数据库选择一二三", Description: "描述描述描述描述描述描述描述描述描述描述描述描述"},
		{Label: "👨‍👩‍👧 family 👍🏽", Description: strings.Repeat("word ", 20)},
		{Label: strings.Repeat("longlabel", 8), Description: "short"},
	}}
	for _, w := range []int{24, 40, 80} {
		for _, h := range []int{8, 12, 24} {
			t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
				q := newQ(wide, qTable)
				check := func(marked string) {
					t.Helper()
					s := q.render(w, h, "", "")
					lines := strings.Split(s, "\n")
					if len(lines) > h {
						t.Errorf("height %d, want at most %d", len(lines), h)
					}
					for _, l := range lines {
						if VisualWidth(l) != w {
							t.Errorf("line width %d, window %d: %q", VisualWidth(l), w, StripAnsi(l))
						}
					}
					in := box(StripAnsi(s))
					if !strings.Contains(in, marked) || !strings.Contains(in, "数据") || !strings.Contains(in, "Esc stop the run") {
						t.Errorf("marked row, tab row or key line missing:\n%s", in)
					}
				}
				check("› 1  ")
				press(t, q, "down")
				check("› 2  ")
				press(t, q, "down")
				check("› 3  ")
				press(t, q, "down")
				check("› 4  ")

				for range 200 {
					if press(t, q, "pgup"); q.scroll.pos == 0 {
						break
					}
				}
				if in := box(StripAnsi(q.render(w, h, "", ""))); !strings.Contains(in, "first a") {
					t.Errorf("first line not reached:\n%s", in)
				}
				press(t, q, "up")
				check("› 3  ")
				for range 200 {
					if press(t, q, "pgdown"); q.scroll.pos == q.scroll.max {
						break
					}
				}
				if in := box(StripAnsi(q.render(w, h, "", ""))); !strings.Contains(in, "4  Type") {
					t.Errorf("last line not reached:\n%s", in)
				}
			})
		}
	}

	q := newQ(qDatabase)
	q.render(80, 24, "", "")
	if _, handled, _ := q.handleKey(qKeys["pgup"]); handled {
		t.Error("PgUp was handled although everything fits")
	}
}

func TestQuestionRender_NoScrollHintWhenItFits(t *testing.T) {
	full := len(strings.Split(newQ(qAuth, qTable).render(80, 0, "", ""), "\n"))
	for h := full; h >= full-2; h-- {
		q := newQ(qAuth, qTable)
		s := StripAnsi(q.render(80, h, "", ""))
		if n := len(strings.Split(s, "\n")); n > h || strings.Contains(s, "PgUp") || q.scroll.max != 0 {
			t.Errorf("height %d: %d lines, scrollMax %d:\n%s", h, n, q.scroll.max, s)
		}
	}
	if s := newQ(qAuth, qTable).render(80, full-3, "", ""); !strings.Contains(s, "PgUp") {
		t.Errorf("height %d: no scroll hint:\n%s", full-3, StripAnsi(s))
	}
}

func TestTypedTextShowsItsEndAfterTheWindowShrinks(t *testing.T) {
	typed := strings.Repeat("0123456789", 6) + "END"
	for name, open := range map[string]func(*Model){
		"question": func(m *Model) {
			sendQuestion(m, "main", tools.Question{Question: "Why?", Label: "why"})
		},
		"steer": func(m *Model) {
			sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls")})
			typeRunes(m, "4")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel(100, 30)
			open(m)
			typeRunes(m, typed)
			requireView(t, m, typed)
			m.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
			if out := viewText(m); !strings.Contains(out, "789END") {
				t.Errorf("the end of the text is not shown:\n%s", out)
			}
			m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			requireView(t, m, typed)
		})
	}
}
