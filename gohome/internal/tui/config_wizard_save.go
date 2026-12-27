package tui

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func (w *ConfigWizard) entryOwned() []string {
	owned := []string{"wire", "baseURL", "apiKey", "apiKeyEnv", "modelName", "contextWindow",
		"maxTokens", "reasoningEffort", "maxTokensField", "thinkingBudget", "promptCache"}
	if w.wire != string(config.WireOpenAI) {
		owned = append(owned, "thinking", "chatTemplateEnableThinking")
	}
	return owned
}

func (w *ConfigWizard) entryValues() map[string]any {
	v := map[string]any{
		"wire":          w.wire,
		"baseURL":       w.baseURL,
		"modelName":     w.modelName,
		"contextWindow": w.ctxWindow,
	}
	switch w.keySource {
	case "env":
		v["apiKeyEnv"] = w.keyValue
	case "literal":
		v["apiKey"] = w.keyValue
	}
	if w.maxTokens > 0 {
		v["maxTokens"] = w.maxTokens
	}
	if w.reasoningEffort != "" {
		v["reasoningEffort"] = w.reasoningEffort
	}
	if w.wire == string(config.WireOpenAI) {
		if w.maxTokensField != "" {
			v["maxTokensField"] = w.maxTokensField
		}
		return v
	}
	if w.thinking != "" {
		v["thinking"] = w.thinking
	}
	if w.thinking == "budget" && w.thinkingBudget > 0 {
		v["thinkingBudget"] = w.thinkingBudget
	}
	if w.promptCache {
		v["promptCache"] = true
	}
	return v
}

func (w *ConfigWizard) buildObject(base map[string]json.RawMessage) map[string]json.RawMessage {
	obj := make(map[string]json.RawMessage, len(base))
	maps.Copy(obj, base)
	editObject(obj, "modelConfig", func(models map[string]json.RawMessage) {
		editObject(models, w.configName, func(e map[string]json.RawMessage) {
			for _, k := range w.entryOwned() {
				delete(e, k)
			}
			for k, v := range w.entryValues() {
				e[k] = rawJSON(v)
			}
		})
	})
	obj["defaultModel"] = rawJSON(w.configName)
	obj["cacheSudoPassword"] = rawJSON(w.sudoCache)
	if w.webSearch {
		editObject(obj, "webSearch", func(ws map[string]json.RawMessage) {
			ws["backend"] = rawJSON("searxng")
			ws["baseURL"] = rawJSON(w.webSearchURL)
		})
	} else {
		delete(obj, "webSearch")
	}
	editObject(obj, "systemPrompt", func(sp map[string]json.RawMessage) {
		setOrDelete(sp, "append", w.appendText)
	})
	editObject(obj, "theme", func(th map[string]json.RawMessage) {
		setOrDelete(th, "selection", w.themeSelection)
		setOrDelete(th, "inlineCodeHighlights", w.themeInlineCode)
	})
	return obj
}

func (w *ConfigWizard) save() error {
	var obj map[string]json.RawMessage
	w.dropped = nil
	if w.opts.Repair != nil {
		obj, w.dropped = config.CarryOver(w.buildObject(nil), w.opts.Current, w.ownedPath, w.check)
	} else {
		base, err := config.ReadObject(w.opts.Path)
		if err != nil {
			return err
		}
		obj = w.buildObject(base)
	}
	if err := w.check(obj); err != nil {
		return err
	}
	if _, err := config.WriteObject(w.opts.Path, obj); err != nil {
		return err
	}
	if w.onSave != nil {
		w.onSave(w.opts.Path)
	}
	return nil
}

func (w *ConfigWizard) ownedPath(p []string) bool {
	switch len(p) {
	case 1:
		switch p[0] {
		case "defaultModel", "cacheSudoPassword":
			return true
		case "webSearch":
			return !w.webSearch
		}
	case 2:
		switch p[0] + "." + p[1] {
		case "webSearch.backend", "webSearch.baseURL", "systemPrompt.append",
			"theme.selection", "theme.inlineCodeHighlights":
			return true
		}
	case 3:
		if p[0] == "modelConfig" && p[1] == w.configName {
			return slices.Contains(w.entryOwned(), p[2])
		}
	}
	return false
}

func (w *ConfigWizard) check(obj map[string]json.RawMessage) error {
	s, err := config.LoadGlobalObject(obj, w.opts.ProjectPath)
	if err != nil {
		return err
	}
	return config.CheckUsedModels(s, w.configName)
}

func editObject(obj map[string]json.RawMessage, key string, fn func(map[string]json.RawMessage)) {
	var sub map[string]json.RawMessage
	if raw, ok := obj[key]; ok {
		_ = json.Unmarshal(raw, &sub)
	}
	if sub == nil {
		sub = map[string]json.RawMessage{}
	}
	fn(sub)
	if len(sub) == 0 {
		delete(obj, key)
		return
	}
	obj[key] = rawJSON(sub)
}

func setOrDelete(obj map[string]json.RawMessage, key, v string) {
	if v == "" {
		delete(obj, key)
		return
	}
	obj[key] = rawJSON(v)
}

func rawJSON(v any) json.RawMessage {
	data, err := config.MarshalNoEscape(v)
	if err != nil {
		panic(err)
	}
	return json.RawMessage(data)
}
