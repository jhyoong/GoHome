package config

import (
	"encoding/json"
	"testing"
)

func object(t *testing.T, text string) map[string]json.RawMessage {
	t.Helper()
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func TestCheckObjects_ProjectCompletesTheGlobalModel(t *testing.T) {
	global := object(t, `{"defaultModel":"a","modelConfig":{"a":{"wire":"openai","modelName":"m","contextWindow":200000}}}`)
	project := object(t, `{"modelConfig":{"a":{"baseURL":"http://localhost:1/v1"}}}`)
	if _, err := CheckObjects(global, project); err != nil {
		t.Errorf("CheckObjects = %v, want a valid setup", err)
	}
	if _, err := CheckObjects(global, nil); err == nil {
		t.Error("CheckObjects without the project = nil, want baseURL is required")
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
