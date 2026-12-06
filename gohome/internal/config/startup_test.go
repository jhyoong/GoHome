package config

import (
	"strings"
	"testing"
)

func TestCheckModelFirstRunOK(t *testing.T) {
	if err := CheckModel(Settings{}, ""); err != nil {
		t.Errorf("first run: %v", err)
	}
}

func TestCheckModelNoDefault(t *testing.T) {
	s := Settings{ModelConfig: map[string]ModelConfig{"a": {ContextWindow: 1}}}
	if err := CheckModel(s, ""); err == nil || !strings.Contains(err.Error(), "no model configured") {
		t.Errorf("err = %v", err)
	}
}

func TestCheckModelNotFound(t *testing.T) {
	s := Settings{ModelConfig: map[string]ModelConfig{"a": {ContextWindow: 1}}}
	if err := CheckModel(s, "b"); err == nil || !strings.Contains(err.Error(), `model config "b" not found`) {
		t.Errorf("err = %v", err)
	}
}

func TestCheckModelBadThinking(t *testing.T) {
	s := Settings{ModelConfig: map[string]ModelConfig{"a": {Wire: WireAnthropic, ContextWindow: 1, Thinking: "sometimes"}}}
	if err := CheckModel(s, "a"); err == nil || !strings.Contains(err.Error(), "unknown thinking value") {
		t.Errorf("err = %v", err)
	}
}

func TestCheckModelBadMaxTokensField(t *testing.T) {
	s := Settings{ModelConfig: map[string]ModelConfig{"a": {Wire: WireOpenAI, ContextWindow: 1, MaxTokensField: "x"}}}
	if err := CheckModel(s, "a"); err == nil || !strings.Contains(err.Error(), "maxTokensField") {
		t.Errorf("err = %v", err)
	}
}

const goodModel = `"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}, "defaultModel": "a"`

func TestDiagnoseOK(t *testing.T) {
	g := writeRaw(t, t.TempDir(), "g.json", `{`+goodModel+`}`)
	s, broken, err := DiagnoseStartup(g, "", "")
	if err != nil || broken || s.DefaultModel != "a" {
		t.Errorf("s=%+v broken=%v err=%v", s.DefaultModel, broken, err)
	}
}

func TestDiagnoseGlobalBroken(t *testing.T) {
	g := writeRaw(t, t.TempDir(), "g.json", `{`+goodModel+`, "systemPrompt": "old"}`)
	_, broken, err := DiagnoseStartup(g, "", "")
	if err == nil || !broken {
		t.Errorf("broken=%v err=%v, want global broken", broken, err)
	}
}

func TestDiagnoseGlobalBadThinking(t *testing.T) {
	g := writeRaw(t, t.TempDir(), "g.json", `{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000, "thinking": "x"}}, "defaultModel": "a"}`)
	_, broken, err := DiagnoseStartup(g, "", "")
	if err == nil || !broken {
		t.Errorf("broken=%v err=%v, want global broken", broken, err)
	}
}

func TestDiagnoseProjectBroken(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{`+goodModel+`}`)
	p := writeRaw(t, dir, "p.json", `{not json`)
	_, broken, err := DiagnoseStartup(g, p, "")
	if err == nil || broken {
		t.Errorf("broken=%v err=%v, want project error, global fine", broken, err)
	}
}

func TestDiagnoseProjectSuppliesField(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m"}}, "defaultModel": "a"}`)
	p := writeRaw(t, dir, "p.json", `{"modelConfig": {"a": {"contextWindow": 8000}}}`)
	if _, broken, err := DiagnoseStartup(g, p, ""); err != nil || broken {
		t.Errorf("broken=%v err=%v, want a clean start", broken, err)
	}
}

func TestDiagnoseModelFlagNotFoundIsNotGlobal(t *testing.T) {
	g := writeRaw(t, t.TempDir(), "g.json", `{`+goodModel+`}`)
	_, broken, err := DiagnoseStartup(g, "", "nope")
	if err == nil || broken {
		t.Errorf("broken=%v err=%v, want error but global fine", broken, err)
	}
}

func TestDiagnoseMissingGlobalFirstRun(t *testing.T) {
	_, broken, err := DiagnoseStartup(t.TempDir()+"/none.json", "", "")
	if err != nil || broken {
		t.Errorf("broken=%v err=%v", broken, err)
	}
}

const twoModelsNoDefault = `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000},
	"b": {"wire": "openai", "baseURL": "http://y", "modelName": "n", "contextWindow": 8000}}}`

func TestDiagnoseNoDefaultFlagTypoIsNotGlobal(t *testing.T) {
	g := writeRaw(t, t.TempDir(), "g.json", twoModelsNoDefault)
	_, broken, err := DiagnoseStartup(g, "", "typo")
	if err == nil || broken {
		t.Errorf("broken=%v err=%v, want an error but global fine", broken, err)
	}
}

func TestDiagnoseNoDefaultProjectTypoIsNotGlobal(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", twoModelsNoDefault)
	p := writeRaw(t, dir, "p.json", `{"defaultModel": "typo"}`)
	_, broken, err := DiagnoseStartup(g, p, "")
	if err == nil || broken {
		t.Errorf("broken=%v err=%v, want an error but global fine", broken, err)
	}
}

func TestDiagnoseProjectModelFaultIsNotGlobal(t *testing.T) {
	dir := t.TempDir()
	// The global entry relies on the project for contextWindow, and the
	// project also sets a bad thinking value.
	g := writeRaw(t, dir, "g.json", `{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m"}}, "defaultModel": "a"}`)
	p := writeRaw(t, dir, "p.json", `{"modelConfig": {"a": {"contextWindow": 8000, "thinking": "x"}}}`)
	_, broken, err := DiagnoseStartup(g, p, "")
	if err == nil || broken {
		t.Errorf("broken=%v err=%v, want an error but global fine", broken, err)
	}
}
