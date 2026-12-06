package config

import (
	"bytes"
	"encoding/json"
	"errors"
)

// SystemPromptConfig is the systemPrompt settings block. Each field is
// optional: nil keeps the built-in section, an empty string removes it.
// Environment false removes the generated environment block. Append is
// added after all other sections.
type SystemPromptConfig struct {
	Identity    *string `json:"identity,omitempty"`
	Tools       *string `json:"tools,omitempty"`
	Style       *string `json:"style,omitempty"`
	Environment *bool   `json:"environment,omitempty"`
	Append      *string `json:"append,omitempty"`
}

// errSystemPromptString is returned for the removed plain-string form.
var errSystemPromptString = errors.New("systemPrompt must be an object with optional identity, tools, style, environment and append fields (the plain-string form was removed)")

// UnmarshalJSON rejects the old plain-string form with a clear message.
func (c *SystemPromptConfig) UnmarshalJSON(b []byte) error {
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '"' {
		return errSystemPromptString
	}
	type plain SystemPromptConfig
	return json.Unmarshal(b, (*plain)(c))
}
