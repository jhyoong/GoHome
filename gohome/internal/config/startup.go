package config

import (
	"errors"
	"fmt"
)

// CheckModel runs the startup checks for model config name in s. An empty
// name with no model configs is a first run and passes. Otherwise the model
// must exist and pass ResolveModel.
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

// DiagnoseStartup loads the merged settings and checks the model to start
// (modelFlag, else defaultModel). On failure, globalBroken reports whether
// the global file is the one to repair (see globalBroken). The error is
// always the one from the merged check.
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

// globalBroken reports whether the global file is the one at fault: it
// fails to load on its own, or its own defaultModel fails the checks. The
// project file must load on its own and its model fields must pass the
// checks, so a fault in the project file never counts against the global
// file. A model named only by --model or the project is not checked here.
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
	ps, err := mergeLayers(nil, "", pl, projectPath, false)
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
