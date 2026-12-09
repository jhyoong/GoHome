package guard

import "slices"

// LoadDenylist reads global and project denylist files, merges them, and
// returns a compiled Denylist.
//
// Rules:
//   - The user layer is the global file. When it is missing or malformed, the
//     built-in DefaultDenyPatterns are the user layer.
//   - A valid global file replaces the built-in defaults.
//   - A project file adds its patterns to the user layer. It never replaces it.
//   - A missing file is not an error; it is treated as absent.
//   - A malformed JSON file is logged and treated as absent.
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
