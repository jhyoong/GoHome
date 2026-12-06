package tui

import (
	"encoding/json"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// entryOwned lists the model config fields the wizard sets or removes on
// the chosen wire. It includes the fields of the other wire, which are
// always removed. On the openai wire, thinking and
// chatTemplateEnableThinking are not owned, so they are kept.
func (w *ConfigWizard) entryOwned() []string {
	owned := []string{"wire", "baseURL", "apiKey", "apiKeyEnv", "modelName", "contextWindow",
		"maxTokens", "reasoningEffort", "maxTokensField", "thinkingBudget", "promptCache"}
	if w.wire != string(config.WireOpenAI) {
		owned = append(owned, "thinking", "chatTemplateEnableThinking")
	}
	return owned
}

// entryValues returns the model config fields the wizard writes. Fields
// left at their default are not included.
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

// buildObject returns base with the wizard's values applied. Keys and
// fields the wizard does not own are kept.
func (w *ConfigWizard) buildObject(base map[string]json.RawMessage) map[string]json.RawMessage {
	obj := make(map[string]json.RawMessage, len(base))
	for k, v := range base {
		obj[k] = v
	}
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

// save writes the wizard's values into the settings file. It refuses to
// write a file that would not load with the project file, or whose saved
// model fails the startup checks.
func (w *ConfigWizard) save() error {
	var obj map[string]json.RawMessage
	w.dropped = nil
	if w.opts.Repair != nil {
		// The file failed to load: start from the wizard's values and carry
		// over what still loads from the broken file.
		obj, w.dropped = config.CarryOver(w.buildObject(nil), w.opts.Current, w.ownedPath, w.check)
	} else {
		base, err := config.ReadObject(w.outputPath)
		if err != nil {
			return err
		}
		obj = w.buildObject(base)
	}
	if err := w.check(obj); err != nil {
		return err
	}
	if err := config.WriteObject(w.outputPath, obj); err != nil {
		return err
	}
	if w.onSave != nil {
		w.onSave(w.outputPath)
	}
	return nil
}

// ownedPath reports whether the wizard sets or removes the setting at path,
// so carry-over must not bring back the old value.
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
			for _, f := range w.entryOwned() {
				if p[2] == f {
					return true
				}
			}
		}
	}
	return false
}

// check reports whether obj loads as the global settings file together
// with the project file, and whether the saved model passes the startup
// checks.
func (w *ConfigWizard) check(obj map[string]json.RawMessage) error {
	s, err := config.LoadGlobalObject(obj, w.opts.ProjectPath)
	if err != nil {
		return err
	}
	return config.CheckModel(s, w.configName)
}

// editObject runs fn on the object stored under key in obj (an empty one
// when the key is missing or not an object). An empty result removes key.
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

// setOrDelete sets key to v, or removes it when v is empty.
func setOrDelete(obj map[string]json.RawMessage, key, v string) {
	if v == "" {
		delete(obj, key)
		return
	}
	obj[key] = rawJSON(v)
}

// rawJSON encodes v, which is always a plain value here.
func rawJSON(v any) json.RawMessage {
	data, err := config.MarshalNoEscape(v)
	if err != nil {
		panic(err)
	}
	return json.RawMessage(data)
}
