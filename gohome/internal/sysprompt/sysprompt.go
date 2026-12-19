// Package sysprompt builds the system prompt from named sections. Each
// section has a built-in default that the systemPrompt settings block can
// replace or remove.
package sysprompt

import (
	"slices"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

// Built-in section texts. What DefaultTools says about subagents must match
// the subagent tool description.
const (
	DefaultIdentity = "You are gohome, an AI coding assistant. You help users with software development tasks."
	DefaultTools    = "You have access to tools for reading and writing files, running shell commands, and spawning subagents.\n" +
		"A subagent runs a well-scoped task in a clean context. Subagents run one at a time, not in parallel: several subagent calls in one message run one after another."
	DefaultStyle = "Be concise and precise. Ask for clarification when requirements are ambiguous."
)

// Prompt holds the resolved text of each section. An empty field is left
// out of the prompt.
type Prompt struct {
	Identity string
	Tools    string
	Style    string
	Env      string
	Skills   string
	Append   string
}

// Skills is the skills section: the list of skills found at startup.
type Skills struct {
	// State is the header word Describe shows: "off", "none found" or
	// "<n> found". Empty means "none found".
	State string
	// Text is the section. Empty leaves it out.
	Text string
}

// Build resolves cfg against the built-in defaults. env is the generated
// environment block and sk the skills section. A nil cfg gives all defaults.
func Build(cfg *config.SystemPromptConfig, env string, sk Skills) Prompt {
	if cfg == nil {
		cfg = &config.SystemPromptConfig{}
	}
	p := Prompt{
		Identity: pick(cfg.Identity, DefaultIdentity),
		Tools:    pick(cfg.Tools, DefaultTools),
		Style:    pick(cfg.Style, DefaultStyle),
		Env:      env,
		Skills:   sk.Text,
		Append:   pick(cfg.Append, ""),
	}
	if cfg.Environment != nil && !*cfg.Environment {
		p.Env = ""
	}
	return p
}

// WithIdentity returns p with its identity replaced by id. An empty id
// returns p unchanged.
func (p Prompt) WithIdentity(id string) Prompt {
	if id != "" {
		p.Identity = id
	}
	return p
}

// Text returns the prompt sent to the model: the non-empty sections in
// order, separated by blank lines.
func (p Prompt) Text() string {
	parts := []string{p.Identity, p.Tools, p.Style, p.Env, p.Skills, p.Append}
	parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
	return strings.Join(parts, "\n\n")
}

// Describe returns the prompt with a header before each section that says
// whether it is the default, custom or removed. It is for display only.
func Describe(cfg *config.SystemPromptConfig, env string, sk Skills) string {
	if cfg == nil {
		cfg = &config.SystemPromptConfig{}
	}
	p := Build(cfg, env, sk)
	envState := "default"
	if cfg.Environment != nil && !*cfg.Environment {
		envState = "removed"
	}
	// Append has no default, so an empty value is the same as not set.
	appendState := "custom"
	if cfg.Append == nil || *cfg.Append == "" {
		appendState = "not set"
	}
	skillsState := sk.State
	if skillsState == "" {
		skillsState = "none found"
	}
	sections := []struct{ name, state, text string }{
		{"identity", state(cfg.Identity), p.Identity},
		{"tools", state(cfg.Tools), p.Tools},
		{"style", state(cfg.Style), p.Style},
		{"environment", envState, p.Env},
		{"skills", skillsState, p.Skills},
		{"append", appendState, p.Append},
	}
	var sb strings.Builder
	for i, s := range sections {
		if i > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString("[" + s.name + ": " + s.state + "]")
		if s.text != "" {
			sb.WriteString("\n" + s.text)
		}
	}
	return sb.String()
}

// pick returns *v when set, else def.
func pick(v *string, def string) string {
	if v != nil {
		return *v
	}
	return def
}

// state names how a text section was set.
func state(v *string) string {
	switch {
	case v == nil:
		return "default"
	case *v == "":
		return "removed"
	}
	return "custom"
}
