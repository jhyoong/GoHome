package config

// SkillsConfig is the skills settings block. Nil fields keep the defaults.
type SkillsConfig struct {
	// Enabled false turns off skill scanning, the skills list, the skill
	// tool and /<skill-name>. Nil means true.
	Enabled *bool `json:"enabled,omitempty"`
	// ReattachOnCompact adds the skills loaded in the summarized part of a
	// session to the compaction summary. Nil means false.
	ReattachOnCompact *bool `json:"reattachOnCompact,omitempty"`
	// Disabled names skills that are treated as not found.
	Disabled []string `json:"disabled,omitempty"`
}

// SkillsEnabled reports whether skills are on. The default is true.
func (s Settings) SkillsEnabled() bool {
	return s.Skills == nil || s.Skills.Enabled == nil || *s.Skills.Enabled
}

// SkillsReattach reports whether loaded skills are re-attached after
// compaction. The default is false.
func (s Settings) SkillsReattach() bool {
	return s.Skills != nil && s.Skills.ReattachOnCompact != nil && *s.Skills.ReattachOnCompact
}

// SkillsDisabled returns the names of the skills turned off one at a time.
func (s Settings) SkillsDisabled() []string {
	if s.Skills == nil {
		return nil
	}
	return s.Skills.Disabled
}
