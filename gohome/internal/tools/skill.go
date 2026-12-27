package tools

import (
	"context"
	"encoding/json"

	"github.com/jhyoong/GoHome/gohome/internal/skills"
)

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

type skillTextShownKey struct{}

func WithSkillTextShown(ctx context.Context, shown func(text string) bool) context.Context {
	return context.WithValue(ctx, skillTextShownKey{}, shown)
}

func SkillAlreadyLoaded(name string) string {
	return "The skill " + name + " is already loaded: its text is earlier in this conversation. Follow that text. Call this tool again only if the text is no longer there."
}

func (t SkillTool) Execute(ctx context.Context, in json.RawMessage) (Result, error) {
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
	if shown, ok := ctx.Value(skillTextShownKey{}).(func(string) bool); ok && shown(text) {
		return Result{Content: SkillAlreadyLoaded(args.Name)}, nil
	}
	return Result{Content: text}, nil
}
