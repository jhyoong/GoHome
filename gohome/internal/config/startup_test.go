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
		wantErr string // empty means no error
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
	cases := []struct {
		name            string
		global, project string // raw JSON; empty means no file
		flag            string
		wantErr         bool
		wantBroken      bool // the global file is the fault
		wantDefault     string
	}{
		{"ok", `{` + goodModel + `}`, ``, "", false, false, "a"},
		{"global broken", `{` + goodModel + `, "systemPrompt": "old"}`, ``, "", true, true, ""},
		{"global bad thinking",
			`{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000, "thinking": "x"}}, "defaultModel": "a"}`,
			``, "", true, true, ""},
		// The project names a global model for the classifier. That is
		// fine when merged, so the project file is not at fault.
		{"project autoMode model from the global file",
			`{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m", "contextWindow": 8000, "thinking": "x"}}, "defaultModel": "a"}`,
			`{"autoMode": {"model": "a"}}`, "", true, true, ""},
		{"project broken", `{` + goodModel + `}`, `{not json`, "", true, false, ""},
		{"project supplies a field",
			`{"modelConfig": {"a": {"wire": "openai", "baseURL": "http://x", "modelName": "m"}}, "defaultModel": "a"}`,
			`{"modelConfig": {"a": {"contextWindow": 8000}}}`, "", false, false, ""},
		{"model flag not found is not the global file", `{` + goodModel + `}`, ``, "nope", true, false, ""},
		{"missing global file is a first run", ``, ``, "", false, false, ""},
		{"no default and a flag typo is not the global file", twoModelsNoDefault, ``, "typo", true, false, ""},
		{"no default and a project typo is not the global file", twoModelsNoDefault, `{"defaultModel": "typo"}`, "", true, false, ""},
		// The global entry relies on the project for contextWindow, and the
		// project also sets a bad thinking value.
		{"project model fault is not the global file",
			`{"modelConfig": {"a": {"wire": "anthropic", "baseURL": "http://x", "modelName": "m"}}, "defaultModel": "a"}`,
			`{"modelConfig": {"a": {"contextWindow": 8000, "thinking": "x"}}}`, "", true, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, p := writeLayers(t, c.global, c.project)
			if g == "" {
				g = filepath.Join(t.TempDir(), "none.json")
			}
			s, broken, err := DiagnoseStartup(g, p, c.flag)
			if (err != nil) != c.wantErr || broken != c.wantBroken {
				t.Errorf("broken=%v err=%v, want broken=%v error=%v", broken, err, c.wantBroken, c.wantErr)
			}
			if c.wantDefault != "" && s.DefaultModel != c.wantDefault {
				t.Errorf("DefaultModel = %q, want %q", s.DefaultModel, c.wantDefault)
			}
		})
	}
}
