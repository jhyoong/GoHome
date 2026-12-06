package sysprompt

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func str(s string) *string { return &s }
func boolp(b bool) *bool   { return &b }

// legacyDefault is the built-in prompt before it was split into sections.
const legacyDefault = `You are gohome, an AI coding assistant. You help users with software development tasks.
You have access to tools for reading and writing files, running shell commands, and spawning subagents.
A subagent runs a well-scoped task in a clean context. Subagents run one at a time, not in parallel: several subagent calls in one message run one after another.
Be concise and precise. Ask for clarification when requirements are ambiguous.`

func TestBuildNilConfigKeepsDefaultText(t *testing.T) {
	got := Build(nil, "").Text()
	want := strings.Join([]string{DefaultIdentity, DefaultTools, DefaultStyle}, "\n\n")
	if got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
	// The wording is unchanged from the old single prompt.
	if strings.ReplaceAll(got, "\n\n", "\n") != legacyDefault {
		t.Errorf("default wording changed:\n%s", got)
	}
}

func TestBuildOrderAndEnv(t *testing.T) {
	cfg := &config.SystemPromptConfig{Identity: str("I"), Tools: str("T"), Style: str("S"), Append: str("A")}
	if got, want := Build(cfg, "E").Text(), "I\n\nT\n\nS\n\nE\n\nA"; got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
}

func TestBuildEmptyRemovesSection(t *testing.T) {
	cfg := &config.SystemPromptConfig{Tools: str(""), Environment: boolp(false)}
	got := Build(cfg, "E").Text()
	want := DefaultIdentity + "\n\n" + DefaultStyle
	if got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
}

func TestBuildEnvironmentTrueKeepsEnv(t *testing.T) {
	cfg := &config.SystemPromptConfig{Environment: boolp(true)}
	if p := Build(cfg, "E"); p.Env != "E" {
		t.Errorf("Env = %q, want E", p.Env)
	}
}

func TestBuildAllRemovedIsEmpty(t *testing.T) {
	cfg := &config.SystemPromptConfig{Identity: str(""), Tools: str(""), Style: str(""), Environment: boolp(false), Append: str("")}
	if got := Build(cfg, "E").Text(); got != "" {
		t.Errorf("Text() = %q, want empty", got)
	}
}

func TestWithIdentityKeepsRest(t *testing.T) {
	p := Prompt{Identity: "I", Tools: "T", Style: "S", Env: "E", Append: "A"}
	if got := p.WithIdentity("X"); got != (Prompt{Identity: "X", Tools: "T", Style: "S", Env: "E", Append: "A"}) {
		t.Errorf("WithIdentity = %+v", got)
	}
	if got := p.WithIdentity(""); got != p {
		t.Errorf("WithIdentity(\"\") = %+v, want unchanged", got)
	}
}

func TestDescribeLabels(t *testing.T) {
	cfg := &config.SystemPromptConfig{Tools: str("T"), Style: str(""), Environment: boolp(true)}
	got := Describe(cfg, "E")
	for _, want := range []string{
		"[identity: default]\n" + DefaultIdentity,
		"[tools: custom]\nT",
		"[style: removed]",
		"[environment: default]\nE",
		"[append: not set]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Describe missing %q:\n%s", want, got)
		}
	}
	order := []string{"[identity", "[tools", "[style", "[environment", "[append"}
	last := -1
	for _, h := range order {
		i := strings.Index(got, h)
		if i < last {
			t.Errorf("%s out of order:\n%s", h, got)
		}
		last = i
	}
}

func TestDescribeRemovedEnvAndCustomAppend(t *testing.T) {
	cfg := &config.SystemPromptConfig{Environment: boolp(false), Append: str("A")}
	got := Describe(cfg, "E")
	if !strings.Contains(got, "[environment: removed]") || !strings.Contains(got, "[append: custom]\nA") {
		t.Errorf("Describe:\n%s", got)
	}
	if strings.Contains(got, "\nE\n") || strings.HasSuffix(got, "\nE") {
		t.Errorf("removed environment text shown:\n%s", got)
	}
}

func TestDescribeEmptyAppendIsNotSet(t *testing.T) {
	got := Describe(&config.SystemPromptConfig{Append: str("")}, "E")
	if !strings.Contains(got, "[append: not set]") {
		t.Errorf("Describe:\n%s", got)
	}
}
