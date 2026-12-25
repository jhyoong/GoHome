// Package sysprompt builds the system prompt.
package sysprompt

import (
	"slices"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

const (
	DefaultIdentity = "You are gohome, an AI coding assistant. You help users with software development tasks."
	DefaultTools    = "You have access to tools for reading and writing files, running shell commands, and spawning subagents.\n" +
		"A subagent runs a well-scoped task in a clean context. Subagents run one at a time, not in parallel: several subagent calls in one message run one after another."
	DefaultStyle = "Be concise and precise. Ask for clarification when requirements are ambiguous."
)

type Prompt struct {
	Identity string
	Tools    string
	Style    string
	Env      string
	Skills   string
	Append   string
}

type Skills struct {
	State string
	Text  string
}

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

func (p Prompt) WithIdentity(id string) Prompt {
	if id != "" {
		p.Identity = id
	}
	return p
}

func (p Prompt) Text() string {
	parts := []string{p.Identity, p.Tools, p.Style, p.Env, p.Skills, p.Append}
	parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
	return strings.Join(parts, "\n\n")
}

func Describe(cfg *config.SystemPromptConfig, env string, sk Skills) string {
	if cfg == nil {
		cfg = &config.SystemPromptConfig{}
	}
	p := Build(cfg, env, sk)
	envState := "default"
	if cfg.Environment != nil && !*cfg.Environment {
		envState = "removed"
	}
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

func pick(v *string, def string) string {
	if v != nil {
		return *v
	}
	return def
}

func state(v *string) string {
	switch {
	case v == nil:
		return "default"
	case *v == "":
		return "removed"
	}
	return "custom"
}
