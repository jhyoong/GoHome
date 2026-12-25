package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

const testKey = "sk-ant-0123456789-SECRETEND"

func wizardAt(step wizardStep, keySource string) *ConfigWizard {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.keySource, w.step = keySource, step
	w.buildStep()
	return w
}

func requireNoKeyPart(t *testing.T, out string) {
	t.Helper()
	for i := 0; i+3 <= len(testKey); i++ {
		if strings.Contains(out, testKey[i:i+3]) {
			t.Fatalf("part %q of the key is shown:\n%s", testKey[i:i+3], out)
		}
	}
}

func TestWizardNeverDrawsTheKey(t *testing.T) {
	for _, width := range []int{1, 5, 20, 80, 200} {
		pasted, typed := wizardAt(wizardStepKeyValue, "literal"), wizardAt(wizardStepKeyValue, "literal")
		pasted.HandlePaste(testKey)
		requireNoKeyPart(t, strings.Join(pasted.Render(width), "\n"))
		for _, r := range testKey {
			typed.HandleInput(tuitest.Text(string(r)))
			requireNoKeyPart(t, strings.Join(typed.Render(width), "\n"))
		}
		typed.HandleInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
		requireNoKeyPart(t, strings.Join(typed.Render(width), "\n"))
	}
	w := wizardAt(wizardStepKeyValue, "literal")
	w.HandlePaste(testKey)
	if out := strings.Join(w.Render(80), "\n"); !strings.Contains(out, strings.Repeat("•", len(testKey))) {
		t.Errorf("no dots for the key:\n%s", out)
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.keyValue != testKey {
		t.Errorf("key = %q, want %q", w.keyValue, testKey)
	}
}

func TestWizardShowsTheKeyVariableName(t *testing.T) {
	w := wizardAt(wizardStepKeyValue, "env")
	w.HandlePaste("MY_KEY\n")
	if out := strings.Join(w.Render(80), "\n"); !strings.Contains(out, "> MY_KEY") {
		t.Errorf("variable name not shown:\n%s", out)
	}
}

func TestPastedKeyLosesWhatCannotBeSeen(t *testing.T) {
	const paste = "\ufeff" + testKey + "\u200b\r\n"
	w := wizardAt(wizardStepKeyValue, "literal")
	w.HandlePaste("\x1b[31m" + paste + "\x1b[0m")
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.keyValue != testKey {
		t.Errorf("wizard key = %q, want %q", w.keyValue, testKey)
	}

	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	openModel(t, e, "a")
	selectField(t, e, "apiKey")
	e.HandleInput(seKey(tea.KeyEnter))
	e.HandlePaste(paste)
	if e.edit.buf != testKey {
		t.Errorf("settings key = %q, want %q", e.edit.buf, testKey)
	}
	requireNoKeyPart(t, strings.Join(e.Render(100), "\n"))
}

func TestWizardPasteIsOneCleanLine(t *testing.T) {
	for in, want := range map[string]string{
		"http://a\nhttp://b":  "http://a http://b",
		"http://a\r\n":        "http://a",
		"http://a\x1b[2J":     `http://a\x1b[2J`,
		"http://a\u202eb":     `http://a\u202eb`,
		"http://a\tb\u200b\r": `http://a b\u200b`,
	} {
		w := wizardAt(wizardStepBaseURL, "")
		w.HandlePaste(in)
		before := len(w.Render(80))
		if w.input.buf != want {
			t.Errorf("paste %q: value %q, want %q", in, w.input.buf, want)
		}
		lines := w.Render(80)
		if got := StripAnsi(lines[len(lines)-2]); got != "> "+want+" " || len(lines) != before {
			t.Errorf("paste %q: input line %q", in, got)
		}
		for _, l := range lines {
			if strings.Contains(l, "\n") {
				t.Errorf("paste %q: a line holds a line break: %q", in, l)
			}
		}
	}
}

func TestInputViewKeepsTheEndInView(t *testing.T) {
	for _, text := range []string{strings.Repeat("abc", 60) + "END", strings.Repeat("日本", 60) + "END"} {
		for width := 1; width < 60; width++ {
			got := StripAnsi(inputView(text, width))
			if VisualWidth(got) > width || !strings.HasSuffix(got, " ") {
				t.Fatalf("width %d: %q is %d wide", width, got, VisualWidth(got))
			}
			if width > 6 && !strings.HasSuffix(got, "END ") {
				t.Fatalf("width %d: the end is not in view: %q", width, got)
			}
		}
	}
	w := wizardAt(wizardStepBaseURL, "")
	w.HandlePaste("http://" + strings.Repeat("x", 100) + "END")
	lines := w.Render(40)
	if row := StripAnsi(lines[len(lines)-2]); VisualWidth(row) > 40 || !strings.HasSuffix(row, "END ") {
		t.Errorf("input row = %q", row)
	}
}

func TestModelNamePasteIsOneCleanLine(t *testing.T) {
	e, _ := newTestSettingsEditor(t, modelA, `{}`)
	e.naming = &nameEdit{}
	e.HandlePaste("my\nmodel\x1b[2J\r\n")
	if want := `my model\x1b[2J`; e.naming.buf != want {
		t.Errorf("name = %q, want %q", e.naming.buf, want)
	}
	e.naming.buf = strings.Repeat("x", 100) + "END"
	if out := StripAnsi(strings.Join(e.Render(60), "\n")); !strings.Contains(out, "END") {
		t.Errorf("the end of the name is not in view:\n%s", out)
	}
}

func TestWizardRefusesWhiteSpaceInTheURL(t *testing.T) {
	for _, in := range []string{"http://a\nhttp://b", "http://a b", "http://a\u00a0b"} {
		w := wizardAt(wizardStepBaseURL, "")
		w.HandlePaste(in)
		w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
		if w.step != wizardStepBaseURL || w.errMsg == "" {
			t.Errorf("%q: step %s, error %q", in, w.step, w.errMsg)
		}
	}
	w := wizardAt(wizardStepBaseURL, "")
	w.HandlePaste(" http://a \n")
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepKeySource || w.baseURL != "http://a" {
		t.Errorf("step %s, base URL %q", w.step, w.baseURL)
	}
}

func TestMaskKey(t *testing.T) {
	for key, want := range map[string]string{
		"": "****", "abcde": "****", "abcdefghijk": "****", "abcdefghijkl": "****ijkl",
	} {
		if got := maskKey(key); got != want {
			t.Errorf("maskKey(%q) = %q, want %q", key, got, want)
		}
	}
}
