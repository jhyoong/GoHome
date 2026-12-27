package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckModel(t *testing.T) {
	one := Settings{ModelConfig: map[string]ModelConfig{"a": {ContextWindow: 1}}}
	cases := []struct {
		name    string
		s       Settings
		model   string
		wantErr string
	}{
		{"first run", Settings{}, "", ""},
		{"no default", one, "", "no model configured"},
		{"not found", one, "b", `model config "b" not found`},
		{"bad thinking", Settings{ModelConfig: map[string]ModelConfig{"a": {Wire: WireAnthropic, ContextWindow: 1, Thinking: "sometimes"}}},
			"a", "unknown thinking value"},
		{"bad maxTokensField", Settings{ModelConfig: map[string]ModelConfig{"a": {Wire: WireOpenAI, ContextWindow: 1, MaxTokensField: "x"}}},
			"a", "maxTokensField"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckModel(c.s, c.model)
			if c.wantErr == "" {
				if err != nil {
					t.Errorf("err = %v, want none", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

const goodModel = `"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}}, "defaultModel": "a"`

const twoModelsNoDefault = `{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000},
	"b": {"wire": "openai", "baseURL": "http://y", "modelName": "n", "contextWindow": 8000}}}`

func TestDiagnoseStartup(t *testing.T) {
	const ab = `"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000}, "b": `
	entry := func(fields string) string {
		return `{"modelConfig": {"a": {"contextWindow": 8000` + fields + `}}, "defaultModel": "a"}`
	}
	cases := []struct {
		name            string
		global, project string
		flag            string
		wantErr         string
		wantBroken      bool
	}{
		{"ok", `{` + goodModel + `}`, ``, "", "", false},
		{"global broken", `{` + goodModel + `, "systemPrompt": "old"}`, ``, "", "systemPrompt must be an object", true},
		{"global bad thinking",
			`{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000, "thinking": "x"}}, "defaultModel": "a"}`,
			``, "", "unknown thinking value", true},
		{"project autoMode model from the global file",
			`{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000, "thinking": "x"}}, "defaultModel": "a"}`,
			`{"autoMode": {"model": "a"}}`, "", "unknown thinking value", true},
		{"project broken", `{` + goodModel + `}`, `{not json`, "", "is not a valid JSON object", false},
		{"project supplies a field",
			`{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m"}}, "defaultModel": "a"}`,
			`{"modelConfig": {"a": {"contextWindow": 8000}}}`, "", "", false},
		{"model flag not found is not the global file", `{` + goodModel + `}`, ``, "nope", `"nope" not found`, false},
		{"missing global file is a first run", ``, ``, "", "", false},
		{"no default and a flag typo is not the global file", twoModelsNoDefault, ``, "typo", `"typo" not found`, false},
		{"no default and a project typo is not the global file", twoModelsNoDefault, `{"defaultModel": "typo"}`, "", `"typo" not found`, false},
		{"project model fault is not the global file",
			`{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m"}}, "defaultModel": "a"}`,
			`{"modelConfig": {"a": {"contextWindow": 8000, "thinking": "x"}}}`, "", "unknown thinking value", false},
		{"unknown wire", entry(`, "wire": "opnai", "baseURL": "http://x", "modelName": "m"`), ``, "", `unknown wire "opnai"`, true},
		{"no wire", entry(`, "baseURL": "http://x", "modelName": "m"`), ``, "", "wire is required", true},
		{"no baseURL", entry(`, "wire": "openai", "modelName": "m"`), ``, "", "baseURL is required", true},
		{"no modelName", entry(`, "wire": "openai", "baseURL": "http://x"`), ``, "", "modelName is required", true},
		{"blank modelName", entry(`, "wire": "openai", "baseURL": "http://x", "modelName": " "`), ``, "", "modelName", true},
		{"unused config is unfinished", `{` + ab + `{"contextWindow": 1}}, "defaultModel": "a"}`, ``, "", "", false},
		{"flag picks the unfinished config", `{` + ab + `{"contextWindow": 1}}, "defaultModel": "a"}`, ``, "b", "wire is required", false},
		{"classifier config is unfinished", `{` + ab + `{"contextWindow": 1}}, "defaultModel": "a", "autoMode": {"model": "b"}}`, ``, "", "wire is required", true},
		{"project finishes the global config", entry(`, "wire": "openai", "modelName": "m"`),
			`{"modelConfig": {"a": {"baseURL": "http://p"}}}`, "", "", false},
		{"a part of a config in the project is not a fault", entry(`, "wire": "opnai", "baseURL": "http://x", "modelName": "m"`),
			`{"modelConfig": {"a": {"contextWindow": 9000}}}`, "", `unknown wire "opnai"`, true},
		{"wrong wire in the project", `{` + goodModel + `}`,
			`{"modelConfig": {"a": {"wire": "opnai", "contextWindow": 8000}}}`, "", `unknown wire "opnai"`, false},
		{"flag typo when the project finishes the global config", entry(`, "modelName": "m"`),
			`{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://p", "contextWindow": 9000}}}`, "typo", `"typo" not found`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := writeLayers(t, c.global, c.project)
			if g == "" {
				g = filepath.Join(t.TempDir(), "none.json")
			}
			s, broken, err := DiagnoseStartup(g, p, c.flag)
			if broken != c.wantBroken {
				t.Errorf("broken = %v, want %v", broken, c.wantBroken)
			}
			if c.wantErr == "" {
				if err != nil || c.global != "" && s.DefaultModel != "a" {
					t.Errorf("DefaultModel = %q, err = %v, want a and no error", s.DefaultModel, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, c.wantErr)
			}
		})
	}
}

func TestDiagnoseStartup_PartialProjectModelDoesNotHideABrokenGlobalFile(t *testing.T) {
	g, p := writeLayers(t, `{"defaultModel":"a","modelConfig":{"a":{"wire":"opnai","baseURL":"http://localhost:1/v1","modelName":"m","contextWindow":200000}}}`, `{"modelConfig":{"a":{"maxTokens":5000}}}`)
	if _, broken, err := DiagnoseStartup(g, p, ""); err == nil || !broken {
		t.Errorf("broken = %v, err = %v, want a broken global file", broken, err)
	}
	if s, err := LoadProject(p); err != nil || s.ModelConfig["a"].MaxTokens != 5000 {
		t.Errorf("LoadProject = %+v, %v, want the partial config", s.ModelConfig, err)
	}
	if _, err := LoadProject(writeRaw(t, t.TempDir(), "s.json", `{"modelConfig":{"a":{"thinking":"loud"}}}`)); err == nil {
		t.Error("LoadProject accepts a wrong value")
	}
}
