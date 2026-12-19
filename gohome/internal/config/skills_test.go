package config

import (
	"slices"
	"testing"
)

func TestSkills_Defaults(t *testing.T) {
	var s Settings
	if !s.SkillsEnabled() || s.SkillsReattach() || len(s.SkillsDisabled()) != 0 {
		t.Errorf("defaults: enabled %v reattach %v disabled %v", s.SkillsEnabled(), s.SkillsReattach(), s.SkillsDisabled())
	}
	s.Skills = &SkillsConfig{}
	if !s.SkillsEnabled() || s.SkillsReattach() {
		t.Errorf("empty block: enabled %v reattach %v", s.SkillsEnabled(), s.SkillsReattach())
	}
}

func TestSkills_ProjectOverridesKey(t *testing.T) {
	g, p := writeLayers(t, `{"skills":{"enabled":false,"disabled":["a"]}}`, `{"skills":{"reattachOnCompact":true}}`)
	s, err := Load(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if s.SkillsEnabled() || !s.SkillsReattach() || !slices.Equal(s.SkillsDisabled(), []string{"a"}) {
		t.Errorf("enabled %v reattach %v disabled %v", s.SkillsEnabled(), s.SkillsReattach(), s.SkillsDisabled())
	}
}

func TestSkills_ProjectListReplaces(t *testing.T) {
	g, p := writeLayers(t, `{"skills":{"disabled":["a"]}}`, `{"skills":{"disabled":["b"]}}`)
	s, err := Load(g, p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.SkillsDisabled(), []string{"b"}) {
		t.Errorf("disabled %v, want [b]", s.SkillsDisabled())
	}
}
