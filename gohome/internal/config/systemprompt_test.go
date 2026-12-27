package config

import (
	"strings"
	"testing"
)

func TestSystemPromptNonObjectRejected(t *testing.T) {
	for _, v := range []string{`"You are a helper."`, `5`, `["x"]`, `true`} {
		g := writeRaw(t, t.TempDir(), "g.json", `{"systemPrompt": `+v+`}`)
		_, err := Load(g, "")
		if err == nil || !strings.Contains(err.Error(), "systemPrompt must be an object") || strings.Contains(err.Error(), "config.plain") {
			t.Errorf("systemPrompt %s: err = %v, want the must-be-an-object error", v, err)
		}
	}
}
