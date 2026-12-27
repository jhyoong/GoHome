package config

import (
	"slices"
	"testing"
)

func TestSkills_Accessors(t *testing.T) {
	var s Settings
	if !s.SkillsEnabled() || s.SkillsReattach() || len(s.SkillsDisabled()) != 0 {
		t.Errorf("defaults: enabled %v reattach %v disabled %v", s.SkillsEnabled(), s.SkillsReattach(), s.SkillsDisabled())
	}
	s.Skills = &SkillsConfig{}
	if !s.SkillsEnabled() || s.SkillsReattach() {
		t.Errorf("empty block: enabled %v reattach %v", s.SkillsEnabled(), s.SkillsReattach())
	}
	s.Skills = &SkillsConfig{Enabled: boolp(false), ReattachOnCompact: boolp(true), Disabled: []string{"a"}}
	if s.SkillsEnabled() || !s.SkillsReattach() || !slices.Equal(s.SkillsDisabled(), []string{"a"}) {
		t.Errorf("set values: enabled %v reattach %v disabled %v", s.SkillsEnabled(), s.SkillsReattach(), s.SkillsDisabled())
	}
}
