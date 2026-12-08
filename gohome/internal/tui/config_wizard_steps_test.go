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

// typeText types s into the wizard and presses Enter.
func typeText(w *ConfigWizard, s string) {
	w.HandleInput(tuitest.Text(s))
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func down(w *ConfigWizard, n int) {
	for range n {
		w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	}
}

// pathTo walks a fresh wizard on the given wire to the step after the
// context window.
func pathTo(t *testing.T, openai bool) *ConfigWizard {
	t.Helper()
	w := NewConfigWizard(WizardOptions{Path: filepath.Join(t.TempDir(), "settings.json")}, func() {}, func(string) {})
	if openai {
		down(w, 1)
	}
	pressEnter(w, 1)
	typeText(w, "http://x")
	down(w, 2) // no key
	pressEnter(w, 1)
	typeText(w, "m")
	typeText(w, "32000")
	return w
}

func readSaved(t *testing.T, w *ConfigWizard) map[string]any {
	t.Helper()
	data, err := os.ReadFile(w.outputPath)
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
	pressEnter(w, 1) // max tokens default
	if w.step != wizardStepReasoningEffort {
		t.Fatalf("step = %s, want reasoning effort", w.step)
	}
	if r := StripAnsi(strings.Join(w.Render(100), "\n")); !strings.Contains(r, "reasoning_effort") || !strings.Contains(r, "Model: reasoning effort") {
		t.Errorf("render:\n%s", r)
	}
	down(w, 3) // high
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
	pressEnter(w, 1) // max tokens default
	if w.step != wizardStepThinking {
		t.Fatalf("step = %s, want thinking", w.step)
	}
	down(w, 1) // budget
	pressEnter(w, 1)
	if w.step != wizardStepThinkingBudget {
		t.Fatalf("step = %s, want thinking budget", w.step)
	}
	down(w, 1) // enter a number
	pressEnter(w, 1)
	typeText(w, "4096")
	if w.step != wizardStepReasoningEffort || w.thinkingBudget != 4096 {
		t.Fatalf("step = %s budget = %d", w.step, w.thinkingBudget)
	}
	pressEnter(w, 1)
	if w.step != wizardStepPromptCache {
		t.Fatalf("step = %s, want prompt cache", w.step)
	}
	// Esc from prompt cache goes back through reasoning to the budget.
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if w.step != wizardStepThinkingBudget {
		t.Errorf("after two Esc: step = %s, want thinking budget", w.step)
	}
}

func TestWizardBudgetMustBeBelowMaxTokens(t *testing.T) {
	w := pathTo(t, false)
	down(w, 1) // enter a number
	pressEnter(w, 1)
	typeText(w, "2048")
	down(w, 1) // budget
	pressEnter(w, 1)
	pressEnter(w, 1) // default budget 10240 >= 2048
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
	pressEnter(w, 1) // enter a number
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
	// openai, no key: wire baseURL keySource modelName ctx maxTokens reasoning field
	// configName sudo web prompt themeSel themeCode confirm = 15
	if !strings.Contains(r, "Setup Wizard (step 6/15) · Model: max output tokens") {
		t.Errorf("header:\n%s", r)
	}
}

// wizardFilled returns a wizard at Confirm with every value set.
func wizardFilled(t *testing.T, outPath, wire string) *ConfigWizard {
	t.Helper()
	w := NewConfigWizard(WizardOptions{Path: outPath}, func() {}, func(string) {})
	w.wire, w.baseURL, w.keySource, w.keyValue = wire, "http://new", "env", "K"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepConfirm
	w.buildStep()
	return w
}

func writeSettings(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSaveKeepsUnaskedEntryFields(t *testing.T) {
	p := writeSettings(t, `{"modelConfig": {"c": {"wire": "anthropic", "baseURL": "http://old", "modelName": "m", "contextWindow": 1000,
		"headers": {"X": "1"}, "idleTimeoutMs": 5, "apiKey": "lit", "maxTokens": 9000}}}`)
	w := wizardFilled(t, p, "anthropic")
	pressEnter(w, 1)
	e := entry(readSaved(t, w), "c")
	if e["baseURL"] != "http://new" || e["headers"] == nil || e["idleTimeoutMs"] != float64(5) {
		t.Errorf("entry = %v", e)
	}
	if _, ok := e["apiKey"]; ok {
		t.Error("apiKey kept although the key source is env")
	}
	if _, ok := e["maxTokens"]; ok {
		t.Error("maxTokens kept although the default was chosen")
	}
}

func TestSaveDropsOtherWireFields(t *testing.T) {
	p := writeSettings(t, `{"modelConfig": {"c": {"wire": "openai", "baseURL": "http://old", "modelName": "m", "contextWindow": 1000,
		"chatTemplateEnableThinking": true, "thinking": "off", "maxTokensField": "max_completion_tokens"}}}`)
	w := wizardFilled(t, p, "anthropic")
	pressEnter(w, 1)
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("save failed: %s", w.errMsg)
	}
	e := entry(readSaved(t, w), "c")
	for _, k := range []string{"chatTemplateEnableThinking", "maxTokensField", "thinking"} {
		if _, ok := e[k]; ok {
			t.Errorf("%s kept on the anthropic wire: %v", k, e)
		}
	}
}

func TestSaveOpenAIKeepsThinking(t *testing.T) {
	p := writeSettings(t, `{"modelConfig": {"c": {"wire": "openai", "baseURL": "http://old", "modelName": "m", "contextWindow": 1000,
		"chatTemplateEnableThinking": true, "thinking": "off", "promptCache": true, "thinkingBudget": 2000}}}`)
	w := wizardFilled(t, p, "openai")
	pressEnter(w, 1)
	e := entry(readSaved(t, w), "c")
	if e["thinking"] != "off" || e["chatTemplateEnableThinking"] != true {
		t.Errorf("openai thinking fields not kept: %v", e)
	}
	if _, ok := e["promptCache"]; ok {
		t.Error("promptCache kept on the openai wire")
	}
	if _, ok := e["thinkingBudget"]; ok {
		t.Error("thinkingBudget kept on the openai wire")
	}
}

func TestSaveWebSearchOffRemovesBlock(t *testing.T) {
	p := writeSettings(t, `{"webSearch": {"backend": "searxng", "baseURL": "http://s", "maxResults": 3}}`)
	w := wizardFilled(t, p, "anthropic")
	pressEnter(w, 1)
	if _, ok := readSaved(t, w)["webSearch"]; ok {
		t.Error("webSearch kept although web search is off")
	}
}

func TestSaveWebSearchOnKeepsOtherFields(t *testing.T) {
	p := writeSettings(t, `{"webSearch": {"backend": "searxng", "baseURL": "http://s", "maxResults": 3}}`)
	w := wizardFilled(t, p, "anthropic")
	w.webSearch, w.webSearchURL = true, "http://new-s"
	w.buildStep()
	pressEnter(w, 1)
	ws := readSaved(t, w)["webSearch"].(map[string]any)
	if ws["baseURL"] != "http://new-s" || ws["maxResults"] != float64(3) {
		t.Errorf("webSearch = %v", ws)
	}
}

func TestSaveAppendKeepsOtherSections(t *testing.T) {
	p := writeSettings(t, `{"systemPrompt": {"style": "", "append": "old"}}`)
	w := wizardFilled(t, p, "anthropic")
	w.appendText = "new rule"
	w.buildStep()
	pressEnter(w, 1)
	sp := readSaved(t, w)["systemPrompt"].(map[string]any)
	if sp["append"] != "new rule" || sp["style"] != "" {
		t.Errorf("systemPrompt = %v", sp)
	}
}

func TestSaveNoExtraRemovesAppendOnly(t *testing.T) {
	p := writeSettings(t, `{"systemPrompt": {"append": "old"}}`)
	w := wizardFilled(t, p, "anthropic")
	pressEnter(w, 1)
	if _, ok := readSaved(t, w)["systemPrompt"]; ok {
		t.Error("empty systemPrompt block kept")
	}
}

func TestSaveThemeDefaultRemovesKey(t *testing.T) {
	p := writeSettings(t, `{"theme": {"selection": "teal", "inlineCodeHighlights": "#123456"}}`)
	w := wizardFilled(t, p, "anthropic")
	w.themeInlineCode = "plum"
	w.buildStep()
	pressEnter(w, 1)
	th := readSaved(t, w)["theme"].(map[string]any)
	if _, ok := th["selection"]; ok || th["inlineCodeHighlights"] != "plum" {
		t.Errorf("theme = %v", th)
	}
}

func TestSaveRefusesUnloadableFile(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "project.json")
	// The project gives the saved model an unknown thinking value.
	if err := os.WriteFile(proj, []byte(`{"modelConfig": {"c": {"thinking": "sometimes"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "settings.json")
	saved := false
	w := NewConfigWizard(WizardOptions{Path: out, ProjectPath: proj}, func() {}, func(string) { saved = true })
	w.wire, w.baseURL, w.keySource, w.modelName, w.ctxWindow, w.configName = "anthropic", "http://x", "none", "m", 1000, "c"
	w.step = wizardStepConfirm
	w.buildStep()
	pressEnter(w, 1)
	if w.step != wizardStepConfirm || !strings.Contains(w.errMsg, "Save failed") || saved {
		t.Fatalf("step = %s errMsg = %q saved = %v", w.step, w.errMsg, saved)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("file written despite failed check")
	}
}

func TestSummaryMasksLiteralKey(t *testing.T) {
	w := wizardFilled(t, filepath.Join(t.TempDir(), "s.json"), "anthropic")
	w.keySource, w.keyValue = "literal", "sk-abcdef1234"
	if s := w.summaryText(); strings.Contains(s, "sk-abcdef1234") || !strings.Contains(s, "****1234") {
		t.Errorf("summary:\n%s", s)
	}
}
