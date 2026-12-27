package tui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func currentObj(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func wizardWith(t *testing.T, current string) *ConfigWizard {
	t.Helper()
	return NewConfigWizard(WizardOptions{Path: filepath.Join(t.TempDir(), "settings.json"), Current: currentObj(t, current)}, func() {}, func(string) {})
}

func rendered(w *ConfigWizard) string { return StripAnsi(strings.Join(w.Render(120), "\n")) }

const currentFull = `{
  "defaultModel": "local",
  "modelConfig": {
    "local": {"wire": "openai", "baseURL": "http://192.168.1.20:8000/v1", "apiKeyEnv": "LOCAL_KEY",
      "modelName": "qwen3", "contextWindow": 128000, "maxTokens": 8000, "reasoningEffort": "high",
      "maxTokensField": "max_completion_tokens"},
    "other": {"wire": "anthropic", "baseURL": "http://o", "modelName": "o", "contextWindow": 1}
  },
  "cacheSudoPassword": true,
  "webSearch": {"backend": "searxng", "baseURL": "http://s:8080"},
  "systemPrompt": {"append": "Run go vet first."},
  "theme": {"selection": "teal", "inlineCodeHighlights": "#abcdef"}
}`

func TestKeepCurrentFirstItem(t *testing.T) {
	w := wizardWith(t, currentFull)
	if r := rendered(w); !strings.Contains(r, "Keep current: openai") {
		t.Fatalf("wire step:\n%s", r)
	}
	pressEnter(w, 1)
	if w.wire != "openai" || w.step != wizardStepBaseURL {
		t.Fatalf("wire = %q step = %s", w.wire, w.step)
	}
	r := rendered(w)
	if !strings.Contains(r, "Keep current: http://192.168.1.20:8000/v1") || !strings.Contains(r, "Enter a new value") {
		t.Fatalf("base URL step:\n%s", r)
	}
	pressEnter(w, 15)
	if w.step != wizardStepConfirm {
		t.Fatalf("step = %s, want confirm", w.step)
	}
	if w.baseURL != "http://192.168.1.20:8000/v1" || w.keySource != "env" || w.keyValue != "LOCAL_KEY" ||
		w.modelName != "qwen3" || w.ctxWindow != 128000 || w.maxTokens != 8000 || w.reasoningEffort != "high" ||
		w.maxTokensField != "max_completion_tokens" || w.configName != "local" || !w.sudoCache ||
		!w.webSearch || w.webSearchURL != "http://s:8080" || w.appendText != "Run go vet first." ||
		w.themeSelection != "teal" || w.themeInlineCode != "#abcdef" {
		t.Errorf("kept values wrong:\n%s", w.summaryText())
	}
}

func TestKeepCurrentEnterNewValue(t *testing.T) {
	w := wizardWith(t, currentFull)
	pressEnter(w, 1)
	down(w, 1)
	pressEnter(w, 1)
	typeText(w, "http://new")
	if w.baseURL != "http://new" || w.step != wizardStepKeySource {
		t.Errorf("baseURL = %q step = %s", w.baseURL, w.step)
	}
}

func TestKeepCurrentMasksLiteralKey(t *testing.T) {
	w := wizardWith(t, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "anthropic", "apiKey": "sk-abcdef1234"}}}`)
	pressEnter(w, 1)
	typeText(w, "http://x")
	if r := rendered(w); !strings.Contains(r, "Keep current: Literal value") {
		t.Fatalf("key source:\n%s", r)
	}
	pressEnter(w, 1)
	r := rendered(w)
	if strings.Contains(r, "sk-abcdef1234") || !strings.Contains(r, "Keep current: ****1234") {
		t.Fatalf("key value step shows the key:\n%s", r)
	}
	pressEnter(w, 1)
	if w.keyValue != "sk-abcdef1234" {
		t.Errorf("kept key = %q", w.keyValue)
	}
	if strings.Contains(w.summaryText(), "sk-abcdef1234") {
		t.Error("summary shows the key")
	}
}

func TestKeepCurrentInvalidValueNotOffered(t *testing.T) {
	w := wizardWith(t, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m", "contextWindow": 0}},
		"theme": {"selection": "rainbow"}}`)
	w.step = wizardStepContextWindow
	w.buildStep()
	if strings.Contains(rendered(w), "Keep current") {
		t.Errorf("context window 0 offered:\n%s", rendered(w))
	}
	w.step = wizardStepThemeSelection
	w.buildStep()
	if strings.Contains(rendered(w), "Keep current") {
		t.Errorf("unknown colour offered:\n%s", rendered(w))
	}
}

func TestKeepCurrentWireChangeHidesThinking(t *testing.T) {
	w := wizardWith(t, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "anthropic", "thinking": "off", "promptCache": true, "reasoningEffort": "low"}}}`)
	w.wire = "anthropic"
	w.step = wizardStepThinking
	w.buildStep()
	if !strings.Contains(rendered(w), "Keep current: off") {
		t.Fatalf("same wire, thinking not offered:\n%s", rendered(w))
	}
	w.wire = "openai"
	w.step = wizardStepReasoningEffort
	w.buildStep()
	if !strings.Contains(rendered(w), "Keep current: low") {
		t.Errorf("reasoning effort should stay on a wire change:\n%s", rendered(w))
	}
	w.wire = "openai"
	w.step = wizardStepMaxTokensField
	w.buildStep()
	if strings.Contains(rendered(w), "Keep current") {
		t.Errorf("anthropic entry offered a maxTokensField:\n%s", rendered(w))
	}
	if _, _, ok := w.keepFor(wizardStepThinking); ok {
		t.Error("thinking offered after the wire changed to openai")
	}
	if _, _, ok := w.keepFor(wizardStepPromptCache); ok {
		t.Error("promptCache offered after the wire changed to openai")
	}
}

func TestKeepCurrentPicksOnlyEntry(t *testing.T) {
	w := wizardWith(t, `{"modelConfig": {"solo": {"wire": "openai", "modelName": "m"}}}`)
	w.step = wizardStepConfigName
	w.buildStep()
	if !strings.Contains(rendered(w), "Keep current: solo") {
		t.Errorf("only entry not used:\n%s", rendered(w))
	}
}

func TestKeepCurrentNoModelWhenAmbiguous(t *testing.T) {
	w := wizardWith(t, `{"modelConfig": {"a": {"wire": "openai"}, "b": {"wire": "anthropic"}}}`)
	if strings.Contains(rendered(w), "Keep current") {
		t.Errorf("model values offered with no defaultModel and two entries:\n%s", rendered(w))
	}
}

func TestKeepCurrentNoneLooksLikeToday(t *testing.T) {
	w := NewConfigWizard(WizardOptions{Path: filepath.Join(t.TempDir(), "s.json")}, func() {}, func(string) {})
	pressEnter(w, 1)
	if w.selectList != nil {
		t.Error("base URL step without a current value should be typed input")
	}
}

func TestKeepCurrentKeySourceNone(t *testing.T) {
	w := wizardWith(t, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "openai", "baseURL": "http://x"}}}`)
	w.wire = "openai"
	w.step = wizardStepKeySource
	w.buildStep()
	if !strings.Contains(rendered(w), "Keep current: No key") {
		t.Fatalf("key source:\n%s", rendered(w))
	}
	pressEnter(w, 1)
	if w.keySource != "none" || w.step != wizardStepModelName {
		t.Errorf("keySource = %q step = %s", w.keySource, w.step)
	}
}

func TestWizardBaseURLIsChecked(t *testing.T) {
	w := wizardWith(t, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "openai", "baseURL": "localhost:8080", "modelName": "m"}}}`)
	pressEnter(w, 1)
	if strings.Contains(rendered(w), "Keep current") {
		t.Errorf("base URL without a scheme offered:\n%s", rendered(w))
	}
	typeText(w, "localhost:9090")
	if w.step != wizardStepBaseURL || !strings.Contains(rendered(w), "must be an http:// or https:// URL") {
		t.Errorf("step %s, want an error:\n%s", w.step, rendered(w))
	}
}

func TestKeepCurrentKeySourceIsTheKeyInUse(t *testing.T) {
	w := wizardWith(t, `{"defaultModel": "a", "modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "apiKey": "sk-abcdef1234", "apiKeyEnv": "K"}}}`)
	pressEnter(w, 2)
	if r := rendered(w); !strings.Contains(r, "Keep current: Literal value") {
		t.Fatalf("key source:\n%s", r)
	}
	pressEnter(w, 2)
	if w.keySource != "literal" || w.keyValue != "sk-abcdef1234" {
		t.Errorf("kept %s %q, want the literal key", w.keySource, w.keyValue)
	}
}

func TestWizardConfigNameIsChecked(t *testing.T) {
	w := wizardWith(t, `{}`)
	w.step = wizardStepConfigName
	w.buildStep()
	typeText(w, "qwen2.5")
	if w.step != wizardStepConfigName || w.errMsg != `must not contain "."` {
		t.Errorf("step = %s, errMsg = %q", w.step, w.errMsg)
	}
}
