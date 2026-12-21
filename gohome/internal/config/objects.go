package config

import (
	"encoding/json"
	"fmt"
)

// Lookup returns the value at path inside obj. It reports false when the
// value is missing or null, or when a parent is not an object.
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

// SetValue sets the value at path inside obj and creates parent objects as
// needed. A parent that is not an object is replaced. It changes obj.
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

// DeleteValue removes the key at path inside obj, then removes the parent
// objects that are left empty. A modelConfig entry is never removed this
// way: delete the path {"modelConfig", name} to remove a whole entry. It
// changes obj.
func DeleteValue(obj map[string]json.RawMessage, path []string) {
	deleteValue(obj, path, true, false)
}

// deleteValue is DeleteValue. top reports that obj is the whole object, and
// models that obj is the modelConfig object, whose entries stay when empty.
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

// Decode merges the project object over the global one and decodes the
// result, starting from the same defaults as merge. It does not validate.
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

// CheckObjects checks that the two objects, written as the global and the
// project file, would load and pass the startup checks. The global object
// must also pass them alone (CheckGlobal), since it is loaded in every other
// folder. An error names the file at fault. It returns the merged settings.
func CheckObjects(global, project map[string]json.RawMessage) (Settings, error) {
	if _, err := CheckGlobal(global); err != nil {
		return Settings{}, err
	}
	data, err := json.Marshal(project)
	if err != nil {
		return Settings{}, err
	}
	if _, err := parseLayer(data, "the project settings"); err != nil {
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
	if err := CheckModel(s, s.DefaultModel); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", name, err)
	}
	return s, nil
}

// CheckGlobal checks that the global object would load on its own, with no
// project file, and that its own defaultModel passes the startup checks, as
// globalBroken does. Errors start with "the global settings".
func CheckGlobal(global map[string]json.RawMessage) (Settings, error) {
	data, err := json.Marshal(global)
	if err != nil {
		return Settings{}, err
	}
	if _, err := parseLayer(data, "the global settings"); err != nil {
		return Settings{}, err
	}
	s, err := Decode(global, nil)
	if err == nil {
		err = s.validate(true)
	}
	if err == nil && s.DefaultModel != "" {
		err = CheckModel(s, s.DefaultModel)
	}
	if err != nil {
		return Settings{}, fmt.Errorf("the global settings: %w", err)
	}
	return s, nil
}
