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
		err := fmt.Errorf("model config %q not found", name)
		if name == s.DefaultModel {
			return s.nameFile(atKey(err, "defaultModel"))
		}
		return s.nameFile(atKey(err, "modelConfig", name))
	}
	_, err := ResolveModel(name, mc)
	return s.nameFile(err)
}

func CheckUsedModels(s Settings, name string) error {
	if err := CheckModel(s, name); err != nil {
		return err
	}
	return checkClassifierModel(s)
}

func checkOwnModels(s Settings) error {
	if s.DefaultModel == "" {
		return checkClassifierModel(s)
	}
	return CheckUsedModels(s, s.DefaultModel)
}

func checkClassifierModel(s Settings) error {
	if s.AutoMode == nil || s.AutoMode.Model == "" {
		return nil
	}
	return CheckModel(s, s.AutoMode.Model)
}

func DiagnoseStartup(globalPath, projectPath, modelFlag string) (s Settings, broken bool, err error) {
	s, err = Load(globalPath, projectPath)
	if err == nil {
		if modelFlag == "" {
			err = CheckUsedModels(s, s.DefaultModel)
		} else if err = CheckUsedModels(s, modelFlag); err != nil && checkOwnModels(s) == nil {
			return s, false, err
		}
	}
	if err == nil {
		return s, false, nil
	}
	return s, globalBroken(globalPath, projectPath), err
}

func globalBroken(globalPath, projectPath string) bool {
	gs, err := Load(globalPath, "")
	if err == nil {
		err = checkOwnModels(gs)
	}
	if err == nil {
		return false
	}
	_, err = LoadProject(projectPath)
	return err == nil
}

func LoadProject(path string) (Settings, error) {
	obj, err := readLayer(path)
	if err != nil {
		return Settings{}, err
	}
	s, err := Decode(nil, obj)
	if err != nil {
		return Settings{}, err
	}
	s.sources = &sources{{}, {path, obj}}
	if err := s.validate(false); err != nil && !errors.Is(err, errRequired) {
		return Settings{}, s.nameFile(err)
	}
	for name, mc := range s.ModelConfig {
		if _, err := ResolveModel(name, mc); err != nil && !errors.Is(err, errRequired) {
			return Settings{}, s.nameFile(err)
		}
	}
	return s, nil
}
