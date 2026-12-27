package tui

import (
	"encoding/json"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

type wizardKey struct {
	path  []string
	value any
}

func (w *ConfigWizard) keys() []wizardKey {
	openai := w.wire == string(config.WireOpenAI)
	var keys []wizardKey
	add := func(use bool, value any, path ...string) {
		if !use {
			value = nil
		}
		keys = append(keys, wizardKey{path, value})
	}
	entry := func(key string, value any, use bool) { add(use, value, "modelConfig", w.configName, key) }
	entry("wire", w.wire, true)
	entry("baseURL", w.baseURL, true)
	entry("modelName", w.modelName, true)
	entry("contextWindow", w.ctxWindow, true)
	entry("apiKey", w.keyValue, w.keySource == "literal")
	entry("apiKeyEnv", w.keyValue, w.keySource == "env")
	entry("maxTokens", w.maxTokens, w.maxTokens > 0)
	entry("reasoningEffort", w.reasoningEffort, w.reasoningEffort != "")
	entry("maxTokensField", w.maxTokensField, openai && w.maxTokensField != "")
	entry("thinkingBudget", w.thinkingBudget, !openai && w.thinking == "budget" && w.thinkingBudget > 0)
	entry("promptCache", true, !openai && w.promptCache)
	if !openai {
		entry("thinking", w.thinking, w.thinking != "")
		entry("chatTemplateEnableThinking", nil, false)
	}

	add(true, w.configName, "defaultModel")
	add(true, w.sudoCache, "cacheSudoPassword")
	if w.webSearch {
		add(true, "searxng", "webSearch", "backend")
		add(true, w.webSearchURL, "webSearch", "baseURL")
	} else {
		add(false, nil, "webSearch")
	}
	add(w.appendText != "", w.appendText, "systemPrompt", "append")
	add(w.themeSelection != "", w.themeSelection, "theme", "selection")
	add(w.themeInlineCode != "", w.themeInlineCode, "theme", "inlineCodeHighlights")
	return keys
}

func (w *ConfigWizard) buildObject(base map[string]json.RawMessage) map[string]json.RawMessage {
	obj := config.CloneObject(base)
	for _, group := range []string{"systemPrompt", "theme"} {
		if len(rawObject(obj, group)) == 0 {
			delete(obj, group)
		}
	}
	for _, k := range w.keys() {
		if k.value == nil {
			config.DeleteValue(obj, k.path)
		} else {
			config.SetValue(obj, k.path, rawJSON(k.value))
		}
	}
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
	return slices.ContainsFunc(w.keys(), func(k wizardKey) bool { return slices.Equal(k.path, p) })
}

func (w *ConfigWizard) check(obj map[string]json.RawMessage) error {
	s, err := config.LoadGlobalObject(obj, w.opts.ProjectPath)
	if err != nil {
		return err
	}
	return config.CheckUsedModels(s, w.configName)
}

func rawJSON(v any) json.RawMessage {
	data, err := config.MarshalNoEscape(v)
	if err != nil {
		panic(err)
	}
	return json.RawMessage(data)
}
