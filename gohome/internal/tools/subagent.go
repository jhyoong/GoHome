package tools

import (
	"context"
	"encoding/json"
	"fmt"
)

// SubagentSpawner is implemented by Agent to spawn an isolated child agent.
// The spawner is responsible for creating the child session, wiring up a writer,
// running the child, and returning the text of the child's final assistant message.
// A non-empty resumeID continues that earlier child with task as its new message.
type SubagentSpawner interface {
	Spawn(ctx context.Context, task, systemPrompt, resumeID string) (resultText string, isError bool, err error)
}

// subagentTool implements the "subagent" tool.
type subagentTool struct {
	spawner SubagentSpawner
}

// NewSubagentTool returns a Tool that spawns an isolated child agent via spawner.
func NewSubagentTool(spawner SubagentSpawner) Tool {
	return &subagentTool{spawner: spawner}
}

func (t *subagentTool) Name() string { return "subagent" }

func (t *subagentTool) Description() string {
	return "Spawn an isolated subagent to execute a well-scoped task. " +
		"Subagents run one at a time, not in parallel: several subagent calls in one message run one after another. " +
		"The subagent has access to the same tools (except subagent itself), " +
		"and its result is the text of its final assistant message. " +
		"Use for tasks that benefit from a clean context and focused system prompt. " +
		"Pass resume_id to continue an earlier subagent with a new message."
}

var subagentSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "task":          {"type": "string", "description": "The task to hand off to the subagent."},
    "system_prompt": {"type": "string", "description": "Optional identity text for the subagent. It replaces only the identity section of the parent system prompt; tool notes, style, environment and appended instructions are kept."},
    "resume_id":     {"type": "string", "description": "ID of an earlier subagent of this session to continue. task is then the new message for it, and system_prompt is ignored."}
  },
  "required": ["task"]
}`)

func (t *subagentTool) InputSchema() json.RawMessage { return subagentSchema }

type subagentInput struct {
	Task         string `json:"task"`
	SystemPrompt string `json:"system_prompt"`
	ResumeID     string `json:"resume_id"`
}

// Execute runs the subagent. A spawn error is returned next to the error
// result, so the agent can see that the child parked.
func (t *subagentTool) Execute(ctx context.Context, in json.RawMessage) (Result, error) {
	var inp subagentInput
	if err := json.Unmarshal(in, &inp); err != nil {
		return Result{IsError: true, Content: fmt.Sprintf("subagent: invalid input: %v", err)}, nil
	}
	if inp.Task == "" {
		return Result{IsError: true, Content: "subagent: task must not be empty"}, nil
	}

	resultText, isError, err := t.spawner.Spawn(ctx, inp.Task, inp.SystemPrompt, inp.ResumeID)
	if err != nil {
		return Result{IsError: true, Content: fmt.Sprintf("subagent: spawn error: %v", err)}, err
	}
	return Result{Content: resultText, IsError: isError}, nil
}
