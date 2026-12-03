package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// mustJSON marshals v to JSON or fatally fails the test.
func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("mustJSON: %v", err)
	}
	return json.RawMessage(b)
}

// fakeSpawner records the last call and returns scripted values.
type fakeSpawner struct {
	lastTask         string
	lastSystemPrompt string
	lastResumeID     string
	called           bool
	resultText       string
	isError          bool
	err              error
}

func (f *fakeSpawner) Spawn(_ context.Context, task, systemPrompt, resumeID string) (string, bool, error) {
	f.called = true
	f.lastTask = task
	f.lastSystemPrompt = systemPrompt
	f.lastResumeID = resumeID
	return f.resultText, f.isError, f.err
}

func TestSubagentTool_Name(t *testing.T) {
	tool := NewSubagentTool(&fakeSpawner{})
	if tool.Name() != "subagent" {
		t.Errorf("Name: got %q, want %q", tool.Name(), "subagent")
	}
}

func TestSubagentTool_ForwardsTaskAndSystemPrompt(t *testing.T) {
	spawner := &fakeSpawner{resultText: "child result", isError: false}
	tool := NewSubagentTool(spawner)

	in := mustJSON(t, map[string]any{
		"task":          "do something useful",
		"system_prompt": "you are a specialist",
	})

	res, err := tool.Execute(context.Background(), in, NullSink{})
	if err != nil {
		t.Fatalf("Execute: unexpected error: %v", err)
	}
	if res.IsError {
		t.Errorf("IsError: got true, want false; content: %s", res.Content)
	}
	if res.Content != "child result" {
		t.Errorf("Content: got %q, want %q", res.Content, "child result")
	}
	if spawner.lastTask != "do something useful" {
		t.Errorf("task forwarded: got %q, want %q", spawner.lastTask, "do something useful")
	}
	if spawner.lastSystemPrompt != "you are a specialist" {
		t.Errorf("system_prompt forwarded: got %q, want %q", spawner.lastSystemPrompt, "you are a specialist")
	}
}

func TestSubagentTool_EmptySystemPrompt(t *testing.T) {
	spawner := &fakeSpawner{resultText: "ok"}
	tool := NewSubagentTool(spawner)

	in := mustJSON(t, map[string]any{"task": "a task"})
	res, err := tool.Execute(context.Background(), in, NullSink{})
	if err != nil {
		t.Fatalf("Execute: unexpected error: %v", err)
	}
	if res.IsError {
		t.Errorf("IsError: got true, want false")
	}
	if spawner.lastSystemPrompt != "" {
		t.Errorf("system_prompt: got %q, want empty", spawner.lastSystemPrompt)
	}
}

func TestSubagentTool_SpawnerIsError(t *testing.T) {
	spawner := &fakeSpawner{resultText: "bad news", isError: true}
	tool := NewSubagentTool(spawner)

	in := mustJSON(t, map[string]any{"task": "fail task"})
	res, err := tool.Execute(context.Background(), in, NullSink{})
	if err != nil {
		t.Fatalf("Execute: unexpected error: %v", err)
	}
	if !res.IsError {
		t.Errorf("IsError: got false, want true")
	}
	if res.Content != "bad news" {
		t.Errorf("Content: got %q, want %q", res.Content, "bad news")
	}
}

func TestSubagentTool_SpawnerReturnsErr(t *testing.T) {
	spawner := &fakeSpawner{err: errors.New("spawn failed")}
	tool := NewSubagentTool(spawner)

	in := mustJSON(t, map[string]any{"task": "crash task"})
	res, err := tool.Execute(context.Background(), in, NullSink{})
	if err != nil {
		t.Fatalf("Execute: unexpected error: %v", err)
	}
	if !res.IsError {
		t.Errorf("IsError: got false, want true")
	}
}

func TestSubagentTool_InvalidJSON(t *testing.T) {
	tool := NewSubagentTool(&fakeSpawner{})
	res, err := tool.Execute(context.Background(), []byte(`not-json`), NullSink{})
	if err != nil {
		t.Fatalf("Execute: unexpected error: %v", err)
	}
	if !res.IsError {
		t.Errorf("IsError: got false, want true for invalid JSON")
	}
}

func TestSubagentTool_ForwardsResumeID(t *testing.T) {
	spawner := &fakeSpawner{resultText: "ok"}
	tool := NewSubagentTool(spawner)

	in := mustJSON(t, map[string]any{"task": "more", "resume_id": "p-sub-1"})
	res, err := tool.Execute(context.Background(), in, NullSink{})
	if err != nil || res.IsError {
		t.Fatalf("Execute: err=%v res=%+v", err, res)
	}
	if spawner.lastResumeID != "p-sub-1" {
		t.Errorf("resume_id forwarded: got %q, want p-sub-1", spawner.lastResumeID)
	}
	if spawner.lastTask != "more" {
		t.Errorf("task forwarded: got %q, want more", spawner.lastTask)
	}
}

func TestSubagentTool_ResumeNeedsTask(t *testing.T) {
	spawner := &fakeSpawner{resultText: "ok"}
	tool := NewSubagentTool(spawner)

	in := mustJSON(t, map[string]any{"resume_id": "p-sub-1"})
	res, err := tool.Execute(context.Background(), in, NullSink{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !res.IsError {
		t.Error("IsError = false, want true for empty task with resume_id")
	}
	if spawner.called {
		t.Error("spawner called for empty task")
	}
}

func TestSubagentTool_SchemaHasResumeID(t *testing.T) {
	tool := NewSubagentTool(&fakeSpawner{})
	var schema struct {
		Properties map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.InputSchema(), &schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	p, ok := schema.Properties["resume_id"]
	if !ok || p.Type != "string" {
		t.Fatalf("resume_id property = %+v, ok=%v", p, ok)
	}
	want := "ID of an earlier subagent of this session to continue. task is then the new message for it, and system_prompt is ignored."
	if p.Description != want {
		t.Errorf("description = %q, want %q", p.Description, want)
	}
	if !strings.Contains(tool.Description(), "Pass resume_id to continue an earlier subagent with a new message.") {
		t.Errorf("tool description missing resume sentence: %q", tool.Description())
	}
}
