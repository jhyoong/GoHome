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

// systemPromptObjectMsg starts the error for a systemPrompt that is not an
// object.
const systemPromptObjectMsg = "systemPrompt must be an object with optional identity, tools, style, environment and append fields"

// UnmarshalJSON rejects any value that is not an object, and names the
// removed plain-string form when the value is a string.
func (c *SystemPromptConfig) UnmarshalJSON(b []byte) error {
	t := bytes.TrimSpace(b)
	switch {
	case len(t) > 0 && t[0] == '"':
		return errors.New(systemPromptObjectMsg + " (the plain-string form was removed)")
	case len(t) == 0 || t[0] != '{' && !bytes.Equal(t, []byte("null")):
		return errors.New(systemPromptObjectMsg)
	}
	type plain SystemPromptConfig
	return json.Unmarshal(b, (*plain)(c))
}
