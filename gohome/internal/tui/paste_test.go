package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func pasteModel() *Model {
	m := sizedModel(80, 24)
	m.inputCh = make(chan agent.UserInput, 1)
	return m
}

func paste(m *Model, text string) {
	m.Update(tea.PasteMsg{Content: text})
}

func requireNothingSent(t *testing.T, m *Model) {
	t.Helper()
	select {
	case got := <-m.inputCh:
		t.Fatalf("paste was submitted: %+v", got)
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

func TestPasteStartsFileSearch(t *testing.T) {
	m := pasteModel()
	_, cmd := m.Update(tea.PasteMsg{Content: "@pars"})

	if m.fileSearch.query != "pars" {
		t.Error("paste of @pars did not start a file search")
	}
	if cmd == nil {
		t.Error("paste of @pars returned no search command")
	}
}

func TestPasteIntoApprovalFields(t *testing.T) {
	tests := []struct {
		name     string
		open     func(m *Model) chan guard.ApprovalDecision
		key      string
		isOpen   func(a *approvalPrompt) bool
		openMsg  string
		paste    string
		field    func(a *approvalPrompt) string
		want     string
		suffix   bool
		password string
	}{
		{
			name:    "pattern",
			open:    func(m *Model) chan guard.ApprovalDecision { return sendShellReq(m, "go test ./...", "^go", false) },
			key:     "e",
			isOpen:  func(a *approvalPrompt) bool { return a.stage == stageRule },
			openMsg: "pattern edit did not open",
			paste:   "go test",
			field:   func(a *approvalPrompt) string { return a.patternInput.Value() },
			want:    "go test",
			suffix:  true,
		},
		{
			name:    "steer",
			open:    func(m *Model) chan guard.ApprovalDecision { return sendShellReq(m, "ls", "^ls", false) },
			key:     "4",
			isOpen:  func(a *approvalPrompt) bool { return a.stage == stageSteer },
			openMsg: "steer mode did not open",
			paste:   "try x",
			field:   func(a *approvalPrompt) string { return a.steerInput.Value() },
			want:    "try x",
		},
		{
			name:     "sudo password",
			open:     func(m *Model) chan guard.ApprovalDecision { return sendSudoReq(m, "main", "sudo true") },
			key:      "1",
			isOpen:   func(a *approvalPrompt) bool { return a.stage == stagePassword },
			openMsg:  "password stage did not open",
			paste:    "pw",
			field:    func(a *approvalPrompt) string { return a.passwordInput.Value() },
			want:     "pw",
			password: "pw",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := pasteModel()
			ch := tt.open(m)
			typeRunes(m, tt.key)
			if !tt.isOpen(m.activeApproval) {
				t.Fatal(tt.openMsg)
			}

			paste(m, tt.paste)

			got := tt.field(m.activeApproval)
			if tt.suffix && !strings.HasSuffix(got, tt.want) || !tt.suffix && got != tt.want {
				t.Errorf("field = %q, want %q", got, tt.want)
			}
			if got := m.editor.Value(); got != "" {
				t.Errorf("editor value = %q, want empty", got)
			}
			requireNoReply(t, ch)
			requireNothingSent(t, m)

			if tt.password != "" {
				pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
				if dec := requireReply(t, ch); dec.SudoPassword != tt.password {
					t.Errorf("password: got %q, want %q", dec.SudoPassword, tt.password)
				}
			}
		})
	}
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
	if typed.input.buf != "abc" || pasted.input.buf != typed.input.buf {
		t.Errorf("wizard: typed %q, pasted %q", typed.input.buf, pasted.input.buf)
	}

	items := []SelectItem{{Value: "a", Label: "abc"}, {Value: "b", Label: "xyz"}}
	typedList, pastedList := NewSelectList(items, nil), NewSelectList(items, nil)
	for _, r := range "abc" {
		typedList.HandleInput(tuitest.Text(string(r)))
	}
	pastedList.HandlePaste("abc")
	if typedList.query.buf != "abc" || pastedList.query.buf != typedList.query.buf {
		t.Errorf("select list query: typed %q, pasted %q", typedList.query.buf, pastedList.query.buf)
	}
	if len(pastedList.filtered) != 1 || len(typedList.filtered) != 1 || pastedList.filtered[0].Value != typedList.filtered[0].Value {
		t.Errorf("select list filter: typed %v, pasted %v", typedList.filtered, pastedList.filtered)
	}
	if pastedList.selected != typedList.selected {
		t.Errorf("select list selection: typed %d, pasted %d", typedList.selected, pastedList.selected)
	}
}

func TestPasteIntoResumeAndModelFilters(t *testing.T) {
	t.Run("resume", func(t *testing.T) {
		typed, pasted := NewSessionBrowser(sampleListings()), NewSessionBrowser(sampleListings())
		for _, r := range "login" {
			typed.HandleInput(tuitest.Text(string(r)))
		}
		m := pasteModel()
		m.activeModal = pasted
		paste(m, "login")
		if pasted.query.buf != "login" || pasted.query.buf != typed.query.buf {
			t.Fatalf("typed %q, pasted %q", typed.query.buf, pasted.query.buf)
		}
		if len(pasted.filtered) != 1 || len(typed.filtered) != 1 {
			t.Fatalf("filtered: typed %d, pasted %d", len(typed.filtered), len(pasted.filtered))
		}
	})
	t.Run("model", func(t *testing.T) {
		typed := NewModelSelector(sampleModelConfigs(), "none", nil)
		pasted := NewModelSelector(sampleModelConfigs(), "none", nil)
		for _, r := range "gpt" {
			typed.HandleInput(tuitest.Text(string(r)))
		}
		m := pasteModel()
		m.activeModal = pasted
		paste(m, "gpt")
		if pasted.query.buf != "gpt" || pasted.query.buf != typed.query.buf {
			t.Fatalf("typed %q, pasted %q", typed.query.buf, pasted.query.buf)
		}
		if len(pasted.filtered) != 1 || len(typed.filtered) != 1 {
			t.Fatalf("filtered: typed %d, pasted %d", len(typed.filtered), len(pasted.filtered))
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

func TestPasteIgnoredWhenThePromptDoesNotFit(t *testing.T) {
	m := sizedModel(100, 30)
	sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls")})
	typeRunes(m, "4")
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 3})
	m.Update(tea.PasteMsg{Content: "hidden"})
	if got := m.activeApproval.steerInput.Value(); got != "" {
		t.Errorf("steer field = %q, want the paste ignored", got)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(tea.PasteMsg{Content: "seen"})
	if got := m.activeApproval.steerInput.Value(); got != "seen" {
		t.Errorf("steer field = %q, want the paste after the window grew", got)
	}
}

func TestPromptKeysNeedNoDrawnFrame(t *testing.T) {
	m := sizedModel(100, 3)
	reply := sendReq(m, guard.ApprovalRequest{SessionID: "main", Tool: "shell", Input: jsonInput("command", "ls")})
	typeRunes(m, "1")
	requireNoReply(t, reply)

	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight})
	if got := m.activeApproval.selected; got != optDenyStop {
		t.Errorf("selected = %d after Right, want the second column", got)
	}
	typeRunes(m, "1")
	requireReply(t, reply)
}

func sampleModelConfigs() map[string]config.ModelConfig {
	return map[string]config.ModelConfig{
		"anthropic": {
			Wire:      config.WireAnthropic,
			ModelName: "claude-sonnet-4-20250514",
		},
		"openai": {
			Wire:      config.WireOpenAI,
			ModelName: "gpt-4o",
		},
	}
}
