package guard

import "slices"

func LoadDenylist(globalPath, projectPath string) (*Denylist, error) {
	merged := DenylistFile{Shell: DefaultDenyPatterns}
	if global, ok := loadJSONFile[DenylistFile](globalPath, "denylist", "absent"); ok {
		merged.Shell = global.Shell
	}
	if project, ok := loadJSONFile[DenylistFile](projectPath, "denylist", "absent"); ok {
		merged.Shell = slices.Concat(merged.Shell, project.Shell)
	}
	return CompileDenylist(merged)
}
