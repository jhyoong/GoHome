package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func typeText(w *ConfigWizard, s string) {
	w.HandleInput(tuitest.Text(s))
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func down(w *ConfigWizard, n int) {
	for range n {
		w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	}
}

func pathTo(t *testing.T, openai bool) *ConfigWizard {
	t.Helper()
	w := NewConfigWizard(WizardOptions{Path: filepath.Join(t.TempDir(), "settings.json")}, func() {}, func(string) {})
	if openai {
		down(w, 1)
	}
	pressEnter(w, 1)
	typeText(w, "http://x")
	down(w, 2)
	pressEnter(w, 1)
	typeText(w, "m")
	typeText(w, "32000")
	return w
}

func readSaved(t *testing.T, w *ConfigWizard) map[string]any {
	t.Helper()
	data, err := os.ReadFile(w.opts.Path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func entry(m map[string]any, name string) map[string]any {
	return m["modelConfig"].(map[string]any)[name].(map[string]any)
}

func TestWizardOpenAIPathShowsReasoningAndField(t *testing.T) {
	w := pathTo(t, true)
	pressEnter(w, 1)
	if w.step != wizardStepReasoningEffort {
		t.Fatalf("step = %s, want reasoning effort", w.step)
	}
	if r := StripAnsi(strings.Join(w.Render(100), "\n")); !strings.Contains(r, "reasoning_effort") || !strings.Contains(r, "Model: reasoning effort") {
		t.Errorf("render:\n%s", r)
	}
	down(w, 3)
	pressEnter(w, 1)
	if w.step != wizardStepMaxTokensField {
		t.Fatalf("step = %s, want maxTokensField", w.step)
	}
	down(w, 1)
	pressEnter(w, 1)
	if w.step != wizardStepConfigName {
		t.Fatalf("step = %s, want config name", w.step)
	}
	if w.reasoningEffort != "high" || w.maxTokensField != config.MaxTokensFieldMaxCompletionTokens {
		t.Errorf("reasoning %q field %q", w.reasoningEffort, w.maxTokensField)
	}
}

func TestWizardAnthropicBudgetPath(t *testing.T) {
	w := pathTo(t, false)
	pressEnter(w, 1)
	if w.step != wizardStepThinking {
		t.Fatalf("step = %s, want thinking", w.step)
	}
	down(w, 1)
	pressEnter(w, 1)
	if w.step != wizardStepThinkingBudget {
		t.Fatalf("step = %s, want thinking budget", w.step)
	}
	down(w, 1)
	pressEnter(w, 1)
	typeText(w, "4096")
	if w.step != wizardStepReasoningEffort || w.thinkingBudget != 4096 {
		t.Fatalf("step = %s budget = %d", w.step, w.thinkingBudget)
	}
	pressEnter(w, 1)
	if w.step != wizardStepPromptCache {
		t.Fatalf("step = %s, want prompt cache", w.step)
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if w.step != wizardStepThinkingBudget {
		t.Errorf("after two Esc: step = %s, want thinking budget", w.step)
	}
}

func TestWizardBudgetMustBeBelowMaxTokens(t *testing.T) {
	w := pathTo(t, false)
	down(w, 1)
	pressEnter(w, 1)
	typeText(w, "2048")
	down(w, 1)
	pressEnter(w, 1)
	pressEnter(w, 1)
	if w.step != wizardStepThinkingBudget || !strings.Contains(w.errMsg, "below max output tokens") {
		t.Fatalf("step = %s errMsg = %q", w.step, w.errMsg)
	}
	down(w, 1)
	pressEnter(w, 1)
	typeText(w, "512")
	if !strings.Contains(w.errMsg, "at least 1024") {
		t.Errorf("errMsg = %q", w.errMsg)
	}
}

func TestWizardTypedInputEscReturnsToList(t *testing.T) {
	w := pathTo(t, false)
	down(w, 1)
	pressEnter(w, 1)
	if w.selectList != nil {
		t.Fatal("expected typed input")
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if w.step != wizardStepMaxTokens || w.selectList == nil {
		t.Errorf("Esc from typed input: step = %s list = %v", w.step, w.selectList != nil)
	}
}

func TestWizardHeaderCountsPath(t *testing.T) {
	w := pathTo(t, true)
	r := StripAnsi(strings.Join(w.Render(100), "\n"))
	if !strings.Contains(r, "Setup Wizard (step 6/15) · Model: max output tokens") {
		t.Errorf("header:\n%s", r)
	}
}

func writeSettings(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWizardSaveMerges(t *testing.T) {
	const (
		entry  = `{"modelConfig": {"c": {"baseURL": "http://old", "modelName": "m", "contextWindow": 1000, `
		search = `{"webSearch": {"backend": "searxng", "baseURL": "http://s", "maxResults": 3}}`
	)
	for _, c := range []struct {
		name, file string
		set        func(w *ConfigWizard)
		want       map[string]string
	}{
		{"fields that are not asked stay", entry + `"wire": "anthropic", "headers": {"X": "1"}, "idleTimeoutMs": 5, "apiKey": "lit", "maxTokens": 9000}}}`,
			func(*ConfigWizard) {},
			map[string]string{"modelConfig.c.baseURL": `"http://new"`, "modelConfig.c.headers": `{"X":"1"}`, "modelConfig.c.idleTimeoutMs": "5",
				"modelConfig.c.apiKey": "", "modelConfig.c.maxTokens": ""}},
		{"to anthropic", entry + `"wire": "openai", "chatTemplateEnableThinking": true, "thinking": "off", "maxTokensField": "max_completion_tokens"}}}`,
			func(*ConfigWizard) {},
			map[string]string{"modelConfig.c.wire": `"anthropic"`, "modelConfig.c.chatTemplateEnableThinking": "", "modelConfig.c.maxTokensField": "", "modelConfig.c.thinking": ""}},
		{"openai keeps thinking", entry + `"wire": "openai", "chatTemplateEnableThinking": true, "thinking": "off", "promptCache": true, "thinkingBudget": 2000}}}`,
			func(w *ConfigWizard) { w.wire = "openai" },
			map[string]string{"modelConfig.c.thinking": `"off"`, "modelConfig.c.chatTemplateEnableThinking": "true", "modelConfig.c.promptCache": "", "modelConfig.c.thinkingBudget": ""}},
		{"web search off", search, func(*ConfigWizard) {}, map[string]string{"webSearch": ""}},
		{"web search on", search, func(w *ConfigWizard) { w.webSearch, w.webSearchURL = true, "http://new-s" },
			map[string]string{"webSearch.baseURL": `"http://new-s"`, "webSearch.maxResults": "3"}},
		{"new instructions", `{"systemPrompt": {"style": "", "append": "old"}}`, func(w *ConfigWizard) { w.appendText = "new rule" },
			map[string]string{"systemPrompt": `{"style":"","append":"new rule"}`}},
		{"no instructions", `{"systemPrompt": {"append": "old"}}`, func(*ConfigWizard) {}, map[string]string{"systemPrompt": ""}},
		{"theme", `{"theme": {"selection": "teal", "inlineCodeHighlights": "#123456"}}`, func(w *ConfigWizard) { w.themeInlineCode = "plum" },
			map[string]string{"theme": `{"inlineCodeHighlights":"plum"}`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := wizardAtConfirm(writeSettings(t, c.file))
			c.set(w)
			pressEnter(w, 1)
			if w.step != wizardStepDenylistOffer {
				t.Fatalf("save failed: %s", w.errMsg)
			}
			for path, want := range c.want {
				if got := fileValue(t, w.opts.Path, strings.Split(path, ".")...); !jsonEqual([]byte(got), []byte(want)) {
					t.Errorf("%s = %s, want %s", path, got, want)
				}
			}
		})
	}
}

func TestSaveRefusesUnloadableFile(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "project.json")
	if err := os.WriteFile(proj, []byte(`{"modelConfig": {"c": {"thinking": "sometimes"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "settings.json")
	saved := false
	w := toConfirm(NewConfigWizard(WizardOptions{Path: out, ProjectPath: proj}, func() {}, func(string) { saved = true }))
	pressEnter(w, 1)
	if w.step != wizardStepConfirm || !strings.Contains(w.errMsg, "Save failed") || saved {
		t.Fatalf("step = %s errMsg = %q saved = %v", w.step, w.errMsg, saved)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("file written despite failed check")
	}
}

func TestSummaryMasksLiteralKey(t *testing.T) {
	w := wizardAtConfirm(filepath.Join(t.TempDir(), "s.json"))
	w.keySource, w.keyValue = "literal", "sk-abcdef1234"
	if s := w.summaryText(); strings.Contains(s, "sk-abcdef1234") || !strings.Contains(s, "****1234") {
		t.Errorf("summary:\n%s", s)
	}
}
