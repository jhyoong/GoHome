package config

import (
	"strings"
	"testing"
)

func TestSystemPromptStringRejected(t *testing.T) {
	g := writeRaw(t, t.TempDir(), "g.json", `{"systemPrompt": "You are a helper."}`)
	_, err := Load(g, "")
	if err == nil {
		t.Fatal("Load accepted a plain-string systemPrompt")
	}
	if !strings.Contains(err.Error(), "plain-string form was removed") {
		t.Errorf("error = %v, want it to name the removed plain-string form", err)
	}
}

func TestSystemPromptProjectEmptyRemoves(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"systemPrompt": {"style": "x"}}`)
	p := writeRaw(t, dir, "p.json", `{"systemPrompt": {"style": ""}}`)
	s, err := Load(g, p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.SystemPrompt == nil || s.SystemPrompt.Style == nil || *s.SystemPrompt.Style != "" {
		t.Errorf("style = %+v, want set to empty", s.SystemPrompt)
	}
}

func TestSystemPromptProjectNullKeepsGlobal(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"systemPrompt": {"append": "g"}}`)
	p := writeRaw(t, dir, "p.json", `{"systemPrompt": null}`)
	s, err := Load(g, p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.SystemPrompt == nil || s.SystemPrompt.Append == nil || *s.SystemPrompt.Append != "g" {
		t.Errorf("append = %+v, want global value g", s.SystemPrompt)
	}
}

func TestSystemPromptFieldMerge(t *testing.T) {
	dir := t.TempDir()
	g := writeRaw(t, dir, "g.json", `{"systemPrompt": {"append": "g", "environment": false}}`)
	p := writeRaw(t, dir, "p.json", `{"systemPrompt": {"identity": "p"}}`)
	s, err := Load(g, p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sp := s.SystemPrompt
	if sp == nil || sp.Identity == nil || *sp.Identity != "p" || sp.Append == nil || *sp.Append != "g" ||
		sp.Environment == nil || *sp.Environment {
		t.Errorf("merged systemPrompt = %+v, want identity p, append g, environment false", sp)
	}
	if sp.Tools != nil || sp.Style != nil {
		t.Errorf("tools/style should be unset: %+v", sp)
	}
}

func TestSystemPromptNonObjectRejected(t *testing.T) {
	for _, v := range []string{`5`, `["x"]`, `true`} {
		g := writeRaw(t, t.TempDir(), "g.json", `{"systemPrompt": `+v+`}`)
		_, err := Load(g, "")
		if err == nil || !strings.Contains(err.Error(), "systemPrompt must be an object") || strings.Contains(err.Error(), "config.plain") {
			t.Errorf("systemPrompt %s: err = %v, want the must-be-an-object error", v, err)
		}
	}
}
