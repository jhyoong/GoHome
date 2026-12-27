package config

import (
	"encoding/json"
	"errors"
	"fmt"
)

func Lookup(obj map[string]json.RawMessage, path []string) (json.RawMessage, bool) {
	cur := obj
	for i, k := range path {
		v, ok := cur[k]
		if !ok || isNull(v) {
			return nil, false
		}
		if i == len(path)-1 {
			return v, true
		}
		var next map[string]json.RawMessage
		if !isObject(v) || json.Unmarshal(v, &next) != nil {
			return nil, false
		}
		cur = next
	}
	return nil, false
}

func SetValue(obj map[string]json.RawMessage, path []string, v json.RawMessage) {
	if len(path) == 0 {
		return
	}
	if len(path) == 1 {
		obj[path[0]] = v
		return
	}
	child := map[string]json.RawMessage{}
	if old, ok := obj[path[0]]; ok && isObject(old) {
		if json.Unmarshal(old, &child) != nil || child == nil {
			child = map[string]json.RawMessage{}
		}
	}
	SetValue(child, path[1:], v)
	obj[path[0]] = mustMarshal(child)
}

func DeleteValue(obj map[string]json.RawMessage, path []string) {
	deleteValue(obj, path, true, false)
}

func deleteValue(obj map[string]json.RawMessage, path []string, top, models bool) {
	if len(path) == 0 {
		return
	}
	if len(path) == 1 {
		delete(obj, path[0])
		return
	}
	old, ok := obj[path[0]]
	if !ok {
		return
	}
	var child map[string]json.RawMessage
	if !isObject(old) || json.Unmarshal(old, &child) != nil {
		return
	}
	deleteValue(child, path[1:], false, top && path[0] == "modelConfig")
	if len(child) == 0 && !models {
		delete(obj, path[0])
		return
	}
	obj[path[0]] = mustMarshal(child)
}

func Decode(global, project map[string]json.RawMessage) (Settings, error) {
	data, err := json.Marshal(mergeObjects(global, project))
	if err != nil {
		return Settings{}, err
	}
	s := Settings{AutoCompact: true}
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("merge the global settings and the project settings: %w", err)
	}
	if s.ModelConfig == nil {
		s.ModelConfig = make(map[string]ModelConfig)
	}
	return s, nil
}

func CheckObjects(global, project map[string]json.RawMessage) (Settings, error) {
	if _, err := CheckGlobal(global); err != nil {
		return Settings{}, err
	}
	data, err := json.Marshal(project)
	if err != nil {
		return Settings{}, err
	}
	if err := checkTypes("the project settings", data); err != nil {
		return Settings{}, err
	}
	name := "the project settings"
	if len(project) == 0 {
		name = "the global settings"
	}
	s, err := Decode(global, project)
	if err != nil {
		return Settings{}, err
	}
	if err := s.validate(true); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", name, err)
	}
	if err := CheckUsedModels(s, s.DefaultModel); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", name, err)
	}
	return s, nil
}

func CheckGlobal(global map[string]json.RawMessage) (Settings, error) {
	data, err := json.Marshal(global)
	if err != nil {
		return Settings{}, err
	}
	if err := checkTypes("the global settings", data); err != nil {
		return Settings{}, err
	}
	s, err := Decode(global, nil)
	if err == nil {
		err = s.validate(true)
	}
	if err == nil {
		if own := checkOwnModels(s); !errors.Is(own, errRequired) {
			err = own
		}
	}
	if err != nil {
		return Settings{}, fmt.Errorf("the global settings: %w", err)
	}
	return s, nil
}
