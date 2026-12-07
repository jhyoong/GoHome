package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

// pasteModel returns a sized model with a buffered input channel, so a test
// can check that a paste never submits.
func pasteModel() *Model {
	m := newSudoTestModel()
	m.inputCh = make(chan string, 1)
	return m
}

// paste sends a paste message and runs the returned command, as Bubble Tea
// would.
func paste(m *Model, text string) {
	_, cmd := m.Update(tea.PasteMsg{Content: text})
	if cmd != nil {
		cmd()
	}
}

// requireNothingSent fails when the model sent text to the agent.
func requireNothingSent(t *testing.T, m *Model) {
	t.Helper()
	select {
	case got := <-m.inputCh:
		t.Fatalf("paste was submitted: %q", got)
	default:
	}
	for _, e := range m.sessions[m.focused].Timeline {
		if e.Kind == KindUser {
			t.Fatalf("paste added a user entry: %q", e.Text)
		}
	}
}

func TestPasteMultiLineGoesToEditor(t *testing.T) {
	m := pasteModel()
	paste(m, "line1\r\nline2\nline3")

	if got := m.editor.Value(); got != "line1\nline2\nline3" {
		t.Errorf("editor value = %q, want %q", got, "line1\nline2\nline3")
	}
	requireNothingSent(t, m)
}

func TestPasteKeepsEscByte(t *testing.T) {
	m := pasteModel()
	paste(m, "echo a\x1bb")

	if got := m.editor.Value(); got != "echo a\x1bb" {
		t.Errorf("editor value = %q, want %q", got, "echo a\x1bb")
	}
	// The text rows, without the coloured top and bottom borders.
	lines := m.editor.Render(80)
	rendered := strings.Join(lines[1:len(lines)-1], "\n")
	rendered = strings.ReplaceAll(rendered, "\x1b[7m", "")
	rendered = strings.ReplaceAll(rendered, "\x1b[0m", "")
	if strings.Contains(rendered, "\x1b") {
		t.Errorf("rendered editor draws the ESC byte: %q", rendered)
	}
}

func TestPasteStartsFileSearch(t *testing.T) {
	m := pasteModel()
	_, cmd := m.Update(tea.PasteMsg{Content: "@pars"})

	if !m.fileSearching {
		t.Error("paste of @pars did not start a file search")
	}
	if cmd == nil {
		t.Error("paste of @pars returned no search command")
	}
}

func TestPasteIntoApprovalPattern(t *testing.T) {
	m := pasteModel()
	ch := sendShellReq(m, "go test ./...", "^go", false)
	typeRunes(m, "e")
	if !m.activeApproval.editing {
		t.Fatal("pattern edit did not open")
	}

	paste(m, "go test")

	if got := m.activeApproval.patternInput.Value(); !strings.HasSuffix(got, "go test") {
		t.Errorf("pattern = %q, want it to end with %q", got, "go test")
	}
	if got := m.editor.Value(); got != "" {
		t.Errorf("editor value = %q, want empty", got)
	}
	requireNoReply(t, ch)
	requireNothingSent(t, m)
}

func TestPasteIntoApprovalSteer(t *testing.T) {
	m := pasteModel()
	ch := sendShellReq(m, "ls", "^ls", false)
	typeRunes(m, "4")
	if !m.activeApproval.steering {
		t.Fatal("steer mode did not open")
	}

	paste(m, "try x")

	if got := m.activeApproval.steerInput.Value(); got != "try x" {
		t.Errorf("steer = %q, want %q", got, "try x")
	}
	if got := m.editor.Value(); got != "" {
		t.Errorf("editor value = %q, want empty", got)
	}
	requireNoReply(t, ch)
	requireNothingSent(t, m)
}

func TestPasteIntoSudoPassword(t *testing.T) {
	m := pasteModel()
	ch := sendSudoReq(m, "main", "sudo true")
	typeRunes(m, "1")
	if !m.activeApproval.sudoStage {
		t.Fatal("password stage did not open")
	}

	paste(m, "pw")

	if got := m.activeApproval.passwordInput.Value(); got != "pw" {
		t.Errorf("password = %q, want %q", got, "pw")
	}
	if got := m.editor.Value(); got != "" {
		t.Errorf("editor value = %q, want empty", got)
	}
	requireNoReply(t, ch)
	requireNothingSent(t, m)
}

func TestPasteIntoApprovalMenuIsDropped(t *testing.T) {
	m := pasteModel()
	ch := sendShellReq(m, "ls", "^ls", false)

	paste(m, "y\n")

	requireNoReply(t, ch)
	if m.activeApproval == nil {
		t.Fatal("approval prompt closed")
	}
	if got := m.editor.Value(); got != "" {
		t.Errorf("editor value = %q, want empty", got)
	}
	requireNothingSent(t, m)
}

func TestPasteIntoWizardAndSelectList(t *testing.T) {
	newWizard := func() *ConfigWizard {
		w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
		// Move past the wire selection to the base URL text step.
		w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
		if w.step != wizardStepBaseURL {
			t.Fatalf("expected step %s, got %s", wizardStepBaseURL, w.step)
		}
		return w
	}
	typed, pasted := newWizard(), newWizard()
	for _, r := range "abc" {
		typed.HandleInput(tuitest.Text(string(r)))
	}
	pasted.HandlePaste("abc")
	if typed.textBuf != "abc" || pasted.textBuf != typed.textBuf {
		t.Errorf("wizard: typed %q, pasted %q", typed.textBuf, pasted.textBuf)
	}

	items := []SelectItem{{Value: "a", Label: "abc"}, {Value: "b", Label: "xyz"}}
	typedList, pastedList := NewSelectList(items, nil), NewSelectList(items, nil)
	for _, r := range "abc" {
		typedList.HandleInput(tuitest.Text(string(r)))
	}
	pastedList.HandlePaste("abc")
	if typedList.query != "abc" || pastedList.query != typedList.query {
		t.Errorf("select list query: typed %q, pasted %q", typedList.query, pastedList.query)
	}
	if len(pastedList.filtered) != 1 || len(typedList.filtered) != 1 || pastedList.filtered[0].Value != typedList.filtered[0].Value {
		t.Errorf("select list filter: typed %v, pasted %v", typedList.filtered, pastedList.filtered)
	}
	if pastedList.selected != typedList.selected {
		t.Errorf("select list selection: typed %d, pasted %d", typedList.selected, pastedList.selected)
	}
}

// A paste into the /resume and /model filters filters the list like typing.
func TestPasteIntoResumeAndModelFilters(t *testing.T) {
	t.Run("resume", func(t *testing.T) {
		typed, pasted := NewSessionBrowser(sampleListings()), NewSessionBrowser(sampleListings())
		for _, r := range "login" {
			typed.HandleInput(tuitest.Text(string(r)))
		}
		m := pasteModel()
		m.activeModal = pasted
		paste(m, "login")
		if pasted.list.query != "login" || pasted.list.query != typed.list.query {
			t.Fatalf("typed %q, pasted %q", typed.list.query, pasted.list.query)
		}
		if len(pasted.list.filtered) != 1 || len(typed.list.filtered) != 1 {
			t.Fatalf("filtered: typed %d, pasted %d", len(typed.list.filtered), len(pasted.list.filtered))
		}
	})
	t.Run("model", func(t *testing.T) {
		typed := NewModelSelector(sampleModelConfigs(), "none")
		pasted := NewModelSelector(sampleModelConfigs(), "none")
		for _, r := range "gpt" {
			typed.HandleInput(tuitest.Text(string(r)))
		}
		m := pasteModel()
		m.activeModal = pasted
		paste(m, "gpt")
		if pasted.list.query != "gpt" || pasted.list.query != typed.list.query {
			t.Fatalf("typed %q, pasted %q", typed.list.query, pasted.list.query)
		}
		if len(pasted.list.filtered) != 1 || len(typed.list.filtered) != 1 {
			t.Fatalf("filtered: typed %d, pasted %d", len(typed.list.filtered), len(pasted.list.filtered))
		}
	})
}

func TestPasteBareCRJoinsNoLines(t *testing.T) {
	m := pasteModel()
	paste(m, "l1\rl2\rl3")

	if got := m.editor.Value(); got != "l1\nl2\nl3" {
		t.Errorf("editor value = %q, want %q", got, "l1\nl2\nl3")
	}
	requireNothingSent(t, m)
}

func TestPasteMixedLineEnds(t *testing.T) {
	m := pasteModel()
	paste(m, "a\r\nb\rc\nd")

	if got := m.editor.Value(); got != "a\nb\nc\nd" {
		t.Errorf("editor value = %q, want %q", got, "a\nb\nc\nd")
	}
}
