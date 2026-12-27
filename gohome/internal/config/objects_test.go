package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLookupSetDelete(t *testing.T) {
	o := obj(t, `{"autoMode":{"timeoutMs":5}}`)
	if v, ok := Lookup(o, []string{"autoMode", "timeoutMs"}); !ok || string(v) != "5" {
		t.Fatalf("Lookup = %s, %v", v, ok)
	}
	if _, ok := Lookup(o, []string{"autoMode", "timeoutMs", "x"}); ok {
		t.Fatal("lookup through a non-object should fail")
	}
	SetValue(o, []string{"retry", "baseMs"}, json.RawMessage("100"))
	if v, ok := Lookup(o, []string{"retry", "baseMs"}); !ok || string(v) != "100" {
		t.Fatalf("after set: %s, %v", v, ok)
	}
	DeleteValue(o, []string{"autoMode", "timeoutMs"})
	if _, ok := o["autoMode"]; ok {
		t.Fatal("empty autoMode should be removed")
	}
	m := obj(t, `{"modelConfig":{"a":{"maxTokens":1}}}`)
	DeleteValue(m, []string{"modelConfig", "a", "maxTokens"})
	if v, ok := Lookup(m, []string{"modelConfig", "a"}); !ok || string(v) != "{}" {
		t.Fatalf("entry = %s, %v", v, ok)
	}
	DeleteValue(m, []string{"modelConfig", "a"})
	if _, ok := m["modelConfig"]; ok {
		t.Fatal("empty modelConfig should be removed")
	}
}

const fullModel = `{"modelConfig":{"a":{"wire":"openai","baseURL":"http://x/v1","modelName":"m","contextWindow":200000,"apiKey":"k"}}`

func TestCheckObjects(t *testing.T) {
	const noWindow = `{"defaultModel":"a","modelConfig":{"a":{"wire":"openai","baseURL":"http://x/v1","modelName":"m","apiKey":"k"}}}`
	const noURL = `{"defaultModel":"a","modelConfig":{"a":{"wire":"openai","modelName":"m","contextWindow":200000}}}`
	const modelB = `{"modelConfig":{"b":{"wire":"openai","baseURL":"http://x/v1","modelName":"m","contextWindow":1000,"apiKey":"k"}}}`
	const globalFault, projectFault = "the global settings: ", "the project settings: "
	for _, c := range []struct {
		name            string
		global, project string
		layer, wantErr  string
	}{
		{"project completes the global model", noURL, `{"modelConfig":{"a":{"baseURL":"http://localhost:1/v1"}}}`, "", ""},
		{"incomplete global model", noURL, `{}`, globalFault, "baseURL is required"},
		{"no contextWindow", noWindow, `{}`, globalFault, "contextWindow is required"},
		{"contextWindow only in the project", noWindow, `{"modelConfig":{"a":{"contextWindow":1000}}}`, globalFault, "contextWindow is required"},
		{"missing default model", fullModel + `,"defaultModel":"nope"}`, `{}`, globalFault, `"nope" not found`},
		{"global default names a project model", fullModel + `,"defaultModel":"b"}`, modelB, globalFault, `"b"`},
		{"global classifier names a project model", fullModel + `,"defaultModel":"a","autoMode":{"model":"b"}}`, modelB, globalFault, `"b"`},
		{"wrong type in the project", `{}`, `{"maxTokens":"x","shellTimeoutMs":"x"}`, "", "the project settings"},
		{"project default model fault", fullModel + `,"defaultModel":"a"}`, `{"defaultModel":"nope"}`, projectFault, `"nope" not found`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := CheckObjects(obj(t, c.global), obj(t, c.project))
			if c.wantErr == "" {
				if err != nil {
					t.Errorf("err = %v, want none", err)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), c.layer) || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want %q and %q", err, c.layer, c.wantErr)
			}
		})
	}
	if _, err := Decode(obj(t, noWindow), nil); err != nil {
		t.Errorf("Decode = %v, want no validation", err)
	}
	if _, err := CheckGlobal(obj(t, fullModel+`,"defaultModel":"a"}`)); err != nil {
		t.Errorf("CheckGlobal = %v", err)
	}
	s, err := CheckObjects(obj(t, fullModel+`}`), obj(t, `{"modelConfig":{"a":{"maxTokens":4096}}, "defaultModel":"a"}`))
	if err != nil || s.ModelConfig["a"].MaxTokens != 4096 {
		t.Errorf("CheckObjects = %+v, %v, want the merged settings", s.ModelConfig["a"], err)
	}
}
