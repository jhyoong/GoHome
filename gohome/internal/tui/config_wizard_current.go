package tui

import (
	"encoding/json"
	"strconv"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

// wizardKeep is the select value of the "Keep current" item.
const wizardKeep = "__keep"

// wizardCurrent holds the current settings the wizard can offer.
type wizardCurrent struct {
	obj   map[string]json.RawMessage
	name  string                     // chosen model config name; "" means none
	entry map[string]json.RawMessage // chosen model config entry
}

// currentValues picks the model entry to offer: the one named by
// defaultModel, or the only entry when there is exactly one.
func currentValues(obj map[string]json.RawMessage) wizardCurrent {
	c := wizardCurrent{obj: obj}
	var models map[string]json.RawMessage
	_ = json.Unmarshal(obj["modelConfig"], &models)
	name, _ := rawString(obj, "defaultModel")
	if _, ok := models[name]; !ok {
		name = ""
		if len(models) == 1 {
			for n := range models {
				name = n
			}
		}
	}
	if name == "" {
		return c
	}
	if err := json.Unmarshal(models[name], &c.entry); err != nil || c.entry == nil {
		return c
	}
	c.name = name
	return c
}

func rawString(m map[string]json.RawMessage, key string) (string, bool) {
	var s string
	if json.Unmarshal(m[key], &s) != nil || s == "" {
		return "", false
	}
	return s, true
}

func rawInt(m map[string]json.RawMessage, key string) (int, bool) {
	var n int
	if json.Unmarshal(m[key], &n) != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func rawBool(m map[string]json.RawMessage, key string) (bool, bool) {
	raw, ok := m[key]
	if !ok {
		return false, false
	}
	var b bool
	if json.Unmarshal(raw, &b) != nil {
		return false, false
	}
	return b, true
}

func rawObject(m map[string]json.RawMessage, key string) map[string]json.RawMessage {
	var o map[string]json.RawMessage
	_ = json.Unmarshal(m[key], &o)
	return o
}

// keepFor returns the "Keep current" display for step s and a function
// that applies the current value. ok is false when there is no valid
// current value for the step.
func (w *ConfigWizard) keepFor(s wizardStep) (display string, apply func(), ok bool) {
	c := currentValues(w.opts.Current)
	e := c.entry
	entryWire, _ := rawString(e, "wire")
	sameWire := entryWire == w.wire || (entryWire == "" && w.wire != string(config.WireOpenAI))
	keepStr := func(m map[string]json.RawMessage, key string, set *string) (string, func(), bool) {
		v, ok := rawString(m, key)
		return v, func() { *set = v }, ok
	}

	switch s {
	case wizardStepWire:
		if entryWire == string(config.WireAnthropic) || entryWire == string(config.WireOpenAI) {
			return entryWire, func() { w.wire = entryWire }, true
		}
	case wizardStepBaseURL:
		return keepStr(e, "baseURL", &w.baseURL)
	case wizardStepKeySource:
		if c.name == "" {
			return "", nil, false
		}
		if _, ok := rawString(e, "apiKeyEnv"); ok {
			return "Environment variable", func() { w.keySource = "env" }, true
		}
		if _, ok := rawString(e, "apiKey"); ok {
			return "Literal value", func() { w.keySource = "literal" }, true
		}
		return "No key", func() { w.keySource = "none" }, true
	case wizardStepKeyValue:
		if w.keySource == "env" {
			return keepStr(e, "apiKeyEnv", &w.keyValue)
		}
		if k, ok := rawString(e, "apiKey"); ok && w.keySource == "literal" {
			return maskKey(k), func() { w.keyValue = k }, true
		}
	case wizardStepModelName:
		return keepStr(e, "modelName", &w.modelName)
	case wizardStepContextWindow:
		if n, ok := rawInt(e, "contextWindow"); ok {
			return strconv.Itoa(n), func() { w.ctxWindow = n }, true
		}
	case wizardStepMaxTokens:
		if n, ok := rawInt(e, "maxTokens"); ok {
			return strconv.Itoa(n), func() { w.maxTokens = n }, true
		}
	case wizardStepReasoningEffort:
		return keepStr(e, "reasoningEffort", &w.reasoningEffort)
	case wizardStepMaxTokensField:
		if v, ok := rawString(e, "maxTokensField"); ok && sameWire &&
			config.ValidateMaxTokensField("", config.ModelConfig{MaxTokensField: v}) == nil {
			return v, func() { w.maxTokensField = v }, true
		}
	case wizardStepThinking:
		if v, ok := rawString(e, "thinking"); ok && sameWire && (v == "off" || v == "adaptive" || v == "budget") {
			return v, func() {
				w.thinking = v
				if v == "adaptive" {
					w.thinking = ""
				}
			}, true
		}
	case wizardStepThinkingBudget:
		if n, ok := rawInt(e, "thinkingBudget"); ok && sameWire && w.checkBudget(n) == nil {
			return strconv.Itoa(n), func() { w.thinkingBudget = n }, true
		}
	case wizardStepPromptCache:
		if b, ok := rawBool(e, "promptCache"); ok && sameWire {
			return onOff(b), func() { w.promptCache = b }, true
		}
	case wizardStepConfigName:
		if c.name != "" {
			return c.name, func() { w.configName = c.name }, true
		}
	case wizardStepSudoCache:
		if b, ok := rawBool(c.obj, "cacheSudoPassword"); ok {
			label := "No"
			if b {
				label = "Yes"
			}
			return label, func() { w.sudoCache = b }, true
		}
	case wizardStepWebSearch:
		ws := rawObject(c.obj, "webSearch")
		if u, ok := rawString(ws, "baseURL"); ok &&
			(config.WebSearchConfig{Backend: "searxng", BaseURL: u}).Validate() == nil {
			return "SearXNG", func() { w.webSearch = true }, true
		}
	case wizardStepWebSearchURL:
		ws := rawObject(c.obj, "webSearch")
		if u, ok := rawString(ws, "baseURL"); ok &&
			(config.WebSearchConfig{Backend: "searxng", BaseURL: u}).Validate() == nil {
			return u, func() { w.webSearchURL = u }, true
		}
	case wizardStepSystemPromptAppend:
		return keepStr(rawObject(c.obj, "systemPrompt"), "append", &w.appendText)
	case wizardStepThemeSelection:
		return keepColour(rawObject(c.obj, "theme"), "selection", &w.themeSelection)
	case wizardStepThemeInlineCode:
		return keepColour(rawObject(c.obj, "theme"), "inlineCodeHighlights", &w.themeInlineCode)
	}
	return "", nil, false
}

// keepColour offers a theme colour that style.ParseColor accepts.
func keepColour(th map[string]json.RawMessage, key string, set *string) (string, func(), bool) {
	v, ok := rawString(th, key)
	if !ok {
		return "", nil, false
	}
	if _, err := style.ParseColor(v); err != nil {
		return "", nil, false
	}
	return v, func() { *set = v }, true
}
