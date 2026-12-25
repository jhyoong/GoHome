package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func ReadConfigFiles(globalPath, projectPath string) ConfigFiles {
	f := ConfigFiles{GlobalPath: globalPath, ProjectPath: projectPath}
	f.GlobalData, f.Global, f.GlobalErr = config.ReadRawObject(globalPath)
	f.ProjectData, f.Project, f.ProjectErr = config.ReadRawObject(projectPath)
	return f
}

func (e *SettingsEditor) checkDisk() error {
	for tab, path := range e.paths {
		data, err := config.ReadRaw(path)
		if err != nil && e.errs[tab] != nil {
			continue
		}
		if err != nil {
			return err
		}
		if (data == nil) != (e.data[tab] == nil) || !bytes.Equal(data, e.data[tab]) {
			return fmt.Errorf("%s changed on disk, so nothing was saved. Press r to reload it. Your edits stay", path)
		}
	}
	return nil
}

func (e *SettingsEditor) reload() {
	files := ReadConfigFiles(e.paths[tabGlobal], e.paths[tabProject])
	errs := [2]error{files.GlobalErr, files.ProjectErr}
	for tab, err := range errs {
		if err != nil && e.errs[tab] == nil {
			e.saveErr = err.Error() + ". Fix the file, then press r again"
			return
		}
	}
	row := e.current().id()
	e.data = [2][]byte{files.GlobalData, files.ProjectData}
	e.errs = errs
	for tab, obj := range []map[string]json.RawMessage{files.Global, files.Project} {
		var edited map[string]json.RawMessage
		if obj != nil {
			edited = config.CloneObject(obj)
			replayEdits(edited, nil, e.orig[tab], e.pending(tab))
		}
		e.orig[tab], e.objs[tab] = obj, edited
	}
	e.selectRow(row)
	e.stale, e.saveErr = false, ""
	if !e.dirty(tabGlobal) && !e.dirty(tabProject) {
		e.screen = screenMain
	}
}

func replayEdits(onto map[string]json.RawMessage, path []string, was, now map[string]json.RawMessage) {
	keys := slices.Sorted(maps.Keys(now))
	for k := range was {
		if _, ok := now[k]; !ok {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		at := append(slices.Clone(path), k)
		v, set := now[k]
		if jsonEqual(was[k], v) {
			continue
		}
		var before, after map[string]json.RawMessage
		_ = json.Unmarshal(was[k], &before)
		_ = json.Unmarshal(v, &after)
		switch {
		case !set:
			config.DeleteValue(onto, at)
		case before != nil && after != nil:
			replayEdits(onto, at, before, after)
		default:
			config.SetValue(onto, at, v)
		}
	}
}
