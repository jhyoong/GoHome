package guard

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

func LoadDenylist(globalPath, projectPath string) *Denylist {
	const useBuiltIn = "the built-in patterns are used"
	dl := &Denylist{}

	global := dl.load(globalPath, useBuiltIn)
	dl.add(global)
	turnedOff := global != nil && len(global) == 0
	if dl.empty() && !turnedOff {
		if len(global) > 0 {
			dl.warn(fmt.Sprintf("denylist %s has no valid entry, %s", globalPath, useBuiltIn))
		}
		dl.add(DefaultDenyPatterns)
	}

	dl.add(dl.load(projectPath, "it adds nothing"))
	return dl
}

func (d *Denylist) load(path, instead string) []string {
	keys, found, err := loadJSONFile[map[string]json.RawMessage](path)
	var shell []string
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if !strings.EqualFold(key, "shell") {
			d.warn(fmt.Sprintf("denylist %s: unknown key %q is not used", path, key))
			continue
		}
		var list []string
		if e := json.Unmarshal(keys[key], &list); e != nil {
			err = fileError(path, e)
			continue
		}
		if shell == nil {
			shell = list
		} else {
			shell = append(shell, list...)
		}
	}
	switch {
	case err != nil:
		d.warn(fmt.Sprintf("denylist file skipped, %s: %v", instead, err))
		return nil
	case found && shell == nil:
		d.warn(fmt.Sprintf(`denylist %s has no "shell" list, %s`, path, instead))
	}
	return shell
}
