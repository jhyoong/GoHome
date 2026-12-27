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

func TestDecodeNoValidate(t *testing.T) {
	g := obj(t, `{"defaultModel":"a","modelConfig":{"a":{"wire":"openai","baseURL":"http://x/v1","modelName":"m","apiKey":"k"}}}`)
	if _, err := Decode(g, map[string]json.RawMessage{}); err != nil {
		t.Fatal(err)
	}
	_, err := CheckObjects(g, map[string]json.RawMessage{})
	if err == nil || !strings.Contains(err.Error(), "contextWindow is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckObjectsProjectOverride(t *testing.T) {
	g := obj(t, fullModel+`}`)
	p := obj(t, `{"modelConfig":{"a":{"maxTokens":4096}},"defaultModel":"a"}`)
	s, err := CheckObjects(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if s.ModelConfig["a"].MaxTokens != 4096 {
		t.Fatalf("MaxTokens = %d", s.ModelConfig["a"].MaxTokens)
	}
}

func TestCheckObjectsMissingDefault(t *testing.T) {
	g := obj(t, fullModel+`,"defaultModel":"nope"}`)
	_, err := CheckObjects(g, map[string]json.RawMessage{})
	if err == nil || !strings.Contains(err.Error(), `"nope" not found`) {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckObjectsNamesLayer(t *testing.T) {
	_, err := CheckObjects(obj(t, `{}`), obj(t, `{"maxTokens":"x","shellTimeoutMs":"x"}`))
	if err == nil || !strings.Contains(err.Error(), "the project settings") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckObjectsGlobalNamesProjectModel(t *testing.T) {
	p := obj(t, `{"modelConfig":{"b":{"wire":"openai","baseURL":"http://x/v1","modelName":"m","contextWindow":1000,"apiKey":"k"}}}`)
	for _, g := range []string{
		fullModel + `,"defaultModel":"b"}`,
		fullModel + `,"defaultModel":"a","autoMode":{"model":"b"}}`,
	} {
		_, err := CheckObjects(obj(t, g), p)
		if err == nil || !strings.Contains(err.Error(), "the global settings") || !strings.Contains(err.Error(), `"b"`) {
			t.Errorf("%s: err = %v", g, err)
		}
	}
}

func TestCheckObjectsGlobalCompleteOnlyWithProject(t *testing.T) {
	g := obj(t, `{"defaultModel":"a","modelConfig":{"a":{"wire":"openai","baseURL":"http://x/v1","modelName":"m","apiKey":"k"}}}`)
	p := obj(t, `{"modelConfig":{"a":{"contextWindow":1000}}}`)
	_, err := CheckObjects(g, p)
	if err == nil || !strings.Contains(err.Error(), "the global settings") || !strings.Contains(err.Error(), "contextWindow is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckObjectsProjectFault(t *testing.T) {
	g := obj(t, fullModel+`,"defaultModel":"a"}`)
	_, err := CheckObjects(g, obj(t, `{"defaultModel":"nope"}`))
	if err == nil || !strings.HasPrefix(err.Error(), "the project settings: ") {
		t.Fatalf("err = %v", err)
	}
	if _, err := CheckGlobal(g); err != nil {
		t.Fatal(err)
	}
}
