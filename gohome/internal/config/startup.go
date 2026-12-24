package config

import (
	"errors"
	"fmt"
)

func CheckModel(s Settings, name string) error {
	if name == "" {
		if len(s.ModelConfig) == 0 {
			return nil
		}
		return errors.New("no model configured: set defaultModel in ~/.gohome/settings.json or use --model")
	}
	mc, ok := s.ModelConfig[name]
	if !ok {
		return fmt.Errorf("model config %q not found: check ~/.gohome/settings.json", name)
	}
	_, err := ResolveModel(name, mc)
	return err
}

func DiagnoseStartup(globalPath, projectPath, modelFlag string) (s Settings, broken bool, err error) {
	s, err = Load(globalPath, projectPath)
	if err == nil {
		name := modelFlag
		if name == "" {
			name = s.DefaultModel
		}
		err = CheckModel(s, name)
	}
	if err == nil {
		return s, false, nil
	}
	return s, globalBroken(globalPath, projectPath), err
}

func globalBroken(globalPath, projectPath string) bool {
	gs, err := Load(globalPath, "")
	if err == nil && gs.DefaultModel != "" {
		err = CheckModel(gs, gs.DefaultModel)
	}
	if err == nil {
		return false
	}
	pl, err := readLayer(projectPath)
	if err != nil {
		return false
	}
	ps, err := merge(nil, "", pl, projectPath, false)
	if err != nil {
		return false
	}
	for name, mc := range ps.ModelConfig {
		if _, err := ResolveModel(name, mc); err != nil {
			return false
		}
	}
	return true
}
