package tools

import (
	"context"
	"encoding/json"

	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

// SkillTool returns the instructions of a skill found at startup.
type SkillTool struct {
	Set *skills.Set
}

func (SkillTool) Name() string { return "skill" }

func (SkillTool) Description() string {
	return "Load the instructions of a skill listed in the system prompt. Call it with the skill's name before you start a task that matches the skill's description."
}

var skillSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "name": {"type": "string", "description": "The skill's name, as listed in the system prompt"}
  },
  "required": ["name"]
}`)

func (SkillTool) InputSchema() json.RawMessage { return skillSchema }

// Execute returns the skill's text. An unknown name, a disabled skill or a
// file that cannot be read is an error result, not an error.
func (t SkillTool) Execute(_ context.Context, in json.RawMessage) (Result, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(in, &args); err != nil {
		return Result{Content: "invalid input: " + err.Error(), IsError: true}, nil
	}
	if args.Name == "" {
		return Result{Content: "name is required", IsError: true}, nil
	}
	text, err := t.Set.Load(args.Name)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}, nil
	}
	return Result{Content: text}, nil
}
