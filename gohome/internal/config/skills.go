package config

type SkillsConfig struct {
	Enabled           *bool    `json:"enabled,omitempty"`
	ReattachOnCompact *bool    `json:"reattachOnCompact,omitempty"`
	Disabled          []string `json:"disabled,omitempty"`
}

func (s Settings) SkillsEnabled() bool {
	return s.Skills == nil || s.Skills.Enabled == nil || *s.Skills.Enabled
}

func (s Settings) SkillsReattach() bool {
	return s.Skills != nil && s.Skills.ReattachOnCompact != nil && *s.Skills.ReattachOnCompact
}

func (s Settings) SkillsDisabled() []string {
	if s.Skills == nil {
		return nil
	}
	return s.Skills.Disabled
}
