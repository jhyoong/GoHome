package sysprompt

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

const legacyDefault = `You are gohome, an AI coding assistant. You help users with software development tasks.
You have access to tools for reading and writing files, running shell commands, and spawning subagents.
A subagent runs a well-scoped task in a clean context. Subagents run one at a time, not in parallel: several subagent calls in one message run one after another.
Be concise and precise. Ask for clarification when requirements are ambiguous.`

func TestBuildNilConfigKeepsDefaultText(t *testing.T) {
	got := Build(nil, "", Skills{}).Text()
	want := strings.Join([]string{DefaultIdentity, DefaultTools, DefaultStyle}, "\n\n")
	if got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
	if strings.ReplaceAll(got, "\n\n", "\n") != legacyDefault {
		t.Errorf("default wording changed:\n%s", got)
	}
}

func TestBuild(t *testing.T) {
	tests := []struct {
		name string
		cfg  *config.SystemPromptConfig
		sk   Skills
		want string
	}{
		{
			"environment set to true",
			&config.SystemPromptConfig{Environment: new(true)},
			Skills{State: "off"},
			DefaultIdentity + "\n\n" + DefaultTools + "\n\n" + DefaultStyle + "\n\nE",
		},
		{
			"order and environment",
			&config.SystemPromptConfig{Identity: new("I"), Tools: new("T"), Style: new("S"), Append: new("A")},
			Skills{State: "1 found", Text: "K"},
			"I\n\nT\n\nS\n\nE\n\nK\n\nA",
		},
		{
			"empty removes a section",
			&config.SystemPromptConfig{Tools: new(""), Environment: new(false)},
			Skills{},
			DefaultIdentity + "\n\n" + DefaultStyle,
		},
		{
			"all removed is empty",
			&config.SystemPromptConfig{Identity: new(""), Tools: new(""), Style: new(""), Environment: new(false), Append: new("")},
			Skills{},
			"",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Build(tt.cfg, "E", tt.sk).Text(); got != tt.want {
				t.Errorf("Text() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWithIdentityKeepsRest(t *testing.T) {
	p := Prompt{Identity: "I", Tools: "T", Style: "S", Env: "E", Skills: "K", Append: "A"}
	if got := p.WithIdentity("X"); got != (Prompt{Identity: "X", Tools: "T", Style: "S", Env: "E", Skills: "K", Append: "A"}) {
		t.Errorf("WithIdentity = %+v", got)
	}
	if got := p.WithIdentity(""); got != p {
		t.Errorf("WithIdentity(\"\") = %+v, want unchanged", got)
	}
}

func TestDescribeLabels(t *testing.T) {
	cfg := &config.SystemPromptConfig{Tools: new("T"), Style: new(""), Environment: new(true)}
	got := Describe(cfg, "E", Skills{})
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

func TestDescribeRemovedAndCustom(t *testing.T) {
	tests := []struct {
		name        string
		cfg         *config.SystemPromptConfig
		contains    []string
		notContains []string
	}{
		{
			"removed environment and custom append",
			&config.SystemPromptConfig{Environment: new(false), Append: new("A")},
			[]string{"[environment: removed]", "[append: custom]\nA"},
			[]string{"\nE\n"},
		},
		{
			"empty append is not set",
			&config.SystemPromptConfig{Append: new("")},
			[]string{"[append: not set]"},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Describe(tt.cfg, "E", Skills{})
			for _, want := range tt.contains {
				if !strings.Contains(got, want) {
					t.Errorf("Describe missing %q:\n%s", want, got)
				}
			}
			for _, bad := range tt.notContains {
				if strings.Contains(got, bad) || strings.HasSuffix(got, "\nE") {
					t.Errorf("removed environment text shown:\n%s", got)
				}
			}
		})
	}
}

func TestDescribe_SkillsHeader(t *testing.T) {
	a := "A"
	cfg := &config.SystemPromptConfig{Append: &a}
	got := Describe(cfg, "E", Skills{State: "2 found", Text: "S"})
	if !strings.Contains(got, "[environment: default]\nE\n\n[skills: 2 found]\nS\n\n[append: custom]\nA") {
		t.Errorf("Describe() =\n%s", got)
	}
	for _, state := range []string{"none found", "off"} {
		got := Describe(nil, "E", Skills{State: state})
		if !strings.Contains(got, "[skills: "+state+"]\n\n[append: not set]") {
			t.Errorf("Describe(%s) =\n%s", state, got)
		}
	}
	if got := Describe(nil, "E", Skills{}); !strings.Contains(got, "[skills: none found]") {
		t.Errorf("Describe(zero Skills) =\n%s", got)
	}
}

func TestSubagentOrderIsTheSameInPromptAndTool(t *testing.T) {
	const rule = "Subagents run one at a time, not in parallel: several subagent calls in one message run one after another."
	for name, text := range map[string]string{
		"DefaultTools":              DefaultTools,
		"subagent tool description": tools.NewSubagentTool(nil).Description(),
	} {
		if !strings.Contains(text, rule) {
			t.Errorf("%s does not contain %q", name, rule)
		}
	}
}
