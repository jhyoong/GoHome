package tui

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func ReadConfigFiles(globalPath, projectPath string) ConfigFiles {
	f := ConfigFiles{GlobalPath: globalPath, ProjectPath: projectPath}
	f.GlobalData, f.Global, f.GlobalErr = config.ReadRawObject(globalPath)
	f.ProjectData, f.Project, f.ProjectErr = config.ReadRawObject(projectPath)
	return f
}

const reloadHint = "r reloads both files and drops your changes."

var fileNames = [2]string{"Global", "Project"}

func (e *SettingsEditor) checkDisk() string {
	for tab, path := range e.paths {
		data, err := config.ReadRaw(path)
		if err != nil && e.errs[tab] != nil {
			continue
		}
		if err != nil {
			return fmt.Sprintf("Nothing was saved: the %s file cannot be read. %s (%v)", strings.ToLower(fileNames[tab]), reloadHint, err)
		}
		if (data == nil) != (e.data[tab] == nil) || !bytes.Equal(data, e.data[tab]) {
			return fmt.Sprintf("Nothing was saved: the %s file changed on disk. %s (%s)", strings.ToLower(fileNames[tab]), reloadHint, path)
		}
	}
	return ""
}

func (e *SettingsEditor) reload() {
	files := ReadConfigFiles(e.paths[tabGlobal], e.paths[tabProject])
	files.ProjectSkipped = e.skipped
	tab := e.tab
	*e = *NewSettingsEditor(files, e.opts)
	if tab == tabProject {
		e.switchTab()
	}
}
