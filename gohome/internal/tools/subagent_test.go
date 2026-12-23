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

func TestSubagentTool_Execute(t *testing.T) {
	tests := []struct {
		name       string
		spawner    fakeSpawner
		in         json.RawMessage
		wantError  bool
		wantText   string // checked when not empty
		wantCalled bool
		wantTask   string
		wantPrompt string
		wantResume string
	}{
		{
			name:       "forwards task and system prompt",
			spawner:    fakeSpawner{resultText: "child result"},
			in:         mustJSON(t, map[string]any{"task": "do something useful", "system_prompt": "you are a specialist"}),
			wantText:   "child result",
			wantCalled: true,
			wantTask:   "do something useful",
			wantPrompt: "you are a specialist",
		},
		{
			name:       "empty system prompt",
			spawner:    fakeSpawner{resultText: "ok"},
			in:         mustJSON(t, map[string]any{"task": "a task"}),
			wantCalled: true,
			wantTask:   "a task",
		},
		{
			name:       "spawner reports an error result",
			spawner:    fakeSpawner{resultText: "bad news", isError: true},
			in:         mustJSON(t, map[string]any{"task": "fail task"}),
			wantError:  true,
			wantText:   "bad news",
			wantCalled: true,
			wantTask:   "fail task",
		},
		{
			name:      "invalid JSON",
			in:        json.RawMessage(`not-json`),
			wantError: true,
		},
		{
			name:       "forwards resume id",
			spawner:    fakeSpawner{resultText: "ok"},
			in:         mustJSON(t, map[string]any{"task": "more", "resume_id": "p-sub-1"}),
			wantCalled: true,
			wantTask:   "more",
			wantResume: "p-sub-1",
		},
		{
			name:      "resume needs a task",
			spawner:   fakeSpawner{resultText: "ok"},
			in:        mustJSON(t, map[string]any{"resume_id": "p-sub-1"}),
			wantError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spawner := tt.spawner
			res, err := NewSubagentTool(&spawner).Execute(context.Background(), tt.in)
			if err != nil {
				t.Fatalf("Execute: unexpected error: %v", err)
			}
			if res.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v; content: %s", res.IsError, tt.wantError, res.Content)
			}
			if tt.wantText != "" && res.Content != tt.wantText {
				t.Errorf("Content = %q, want %q", res.Content, tt.wantText)
			}
			if spawner.called != tt.wantCalled {
				t.Errorf("spawner called = %v, want %v", spawner.called, tt.wantCalled)
			}
			if spawner.lastTask != tt.wantTask {
				t.Errorf("task forwarded = %q, want %q", spawner.lastTask, tt.wantTask)
			}
			if spawner.lastSystemPrompt != tt.wantPrompt {
				t.Errorf("system_prompt forwarded = %q, want %q", spawner.lastSystemPrompt, tt.wantPrompt)
			}
			if spawner.lastResumeID != tt.wantResume {
				t.Errorf("resume_id forwarded = %q, want %q", spawner.lastResumeID, tt.wantResume)
			}
		})
	}
}

// TestSubagentTool_ReturnsSpawnError checks that the caller gets the spawn
// error next to the error result, so the agent can see a parked child.
func TestSubagentTool_ReturnsSpawnError(t *testing.T) {
	errX := errors.New("spawn failed")
	spawner := &fakeSpawner{err: errX}
	res, err := NewSubagentTool(spawner).Execute(context.Background(), mustJSON(t, map[string]any{"task": "crash task"}))
	if !errors.Is(err, errX) {
		t.Errorf("err = %v, want %v", err, errX)
	}
	if !res.IsError || !strings.Contains(res.Content, "spawn failed") {
		t.Errorf("result = %+v, want an error result with the text", res)
	}
	if spawner.lastTask != "crash task" {
		t.Errorf("task forwarded = %q", spawner.lastTask)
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
