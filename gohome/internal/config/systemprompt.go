package config

import (
	"encoding/json"
	"errors"
)

type SystemPromptConfig struct {
	Identity    *string `json:"identity,omitempty"`
	Tools       *string `json:"tools,omitempty"`
	Style       *string `json:"style,omitempty"`
	Environment *bool   `json:"environment,omitempty"`
	Append      *string `json:"append,omitempty"`
}

const systemPromptObjectMsg = "systemPrompt must be an object with optional identity, tools, style, environment and append fields"

func (c *SystemPromptConfig) UnmarshalJSON(b []byte) error {
	if _, ok := asObject(b); !ok && !isNull(b) {
		return errors.New(systemPromptObjectMsg)
	}
	type plain SystemPromptConfig
	return json.Unmarshal(b, (*plain)(c))
}
