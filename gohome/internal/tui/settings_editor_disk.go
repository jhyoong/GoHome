package tui

import (
	"bytes"
	"fmt"
	"maps"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func ReadConfigFiles(globalPath, projectPath string) ConfigFiles {
	f := ConfigFiles{GlobalPath: globalPath, ProjectPath: projectPath}
	f.GlobalData, f.Global, f.GlobalErr = config.ReadRawObject(globalPath)
	f.ProjectData, f.Project, f.ProjectErr = config.ReadRawObject(projectPath)
	return f
}

const reloadHint = "Press r to reload. Edits that still fit are kept."

var fileNames = [2]string{"global", "project"}

func (e *SettingsEditor) checkDisk() string {
	for tab, path := range e.paths {
		data, err := config.ReadRaw(path)
		if err != nil && e.errs[tab] != nil {
			continue
		}
		if err != nil {
			return fmt.Sprintf("Nothing was saved: the %s file cannot be read. %s (%v)", fileNames[tab], reloadHint, err)
		}
		if (data == nil) != (e.data[tab] == nil) || !bytes.Equal(data, e.data[tab]) {
			return fmt.Sprintf("Nothing was saved: the %s file changed on disk. %s (%s)", fileNames[tab], reloadHint, path)
		}
	}
	return ""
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
	globalNow := e.objs[tabGlobal]
	origins := map[string]string{}
	e.notes = nil
	for tab, disk := range []object{files.Global, files.Project} {
		done := disk
		if disk != nil {
			r := replay{
				was: e.orig[tab], now: e.objs[tab], disk: disk,
				renamed: e.liveRenames(tab),
				onlyGlobal: func(name string) bool {
					return tab == tabProject && modelIn(globalNow, name) != nil && modelIn(e.objs[tabGlobal], name) == nil
				},
				kept: map[string]bool{}, dropped: map[string]bool{}, origins: origins,
			}
			done = r.run()
			maps.DeleteFunc(e.renamed[tab], func(to, _ string) bool { return r.kept[to] })
			e.notes = append(e.notes, r.notes...)
		}
		e.orig[tab], e.objs[tab] = disk, done
	}
	e.data = [2][]byte{files.GlobalData, files.ProjectData}
	e.errs = errs
	e.selectRow(row)
	e.stale, e.saveErr = false, ""
	e.saveScroll = scrollState{}
	if !e.dirty(tabGlobal) && !e.dirty(tabProject) && len(e.notes) == 0 {
		e.screen = screenMain
	}
}

func (e *SettingsEditor) liveRenames(tab int) map[string]string {
	out := maps.Clone(e.renamed[tab])
	maps.DeleteFunc(out, func(to, from string) bool {
		return modelIn(e.orig[tab], from) == nil || modelIn(e.objs[tab], to) == nil
	})
	return out
}

func (e *SettingsEditor) noteRename(from, to string) {
	names := e.renamed[e.tab]
	if names == nil {
		names = map[string]string{}
		e.renamed[e.tab] = names
	}
	origin, again := names[from]
	delete(names, from)
	if !again {
		origin = from
	}
	if origin != to {
		names[to] = origin
	}
}
