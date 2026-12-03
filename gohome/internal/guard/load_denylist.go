package guard

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
)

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
	if global, ok := loadDenylistFile(globalPath); ok {
		merged.Shell = global.Shell
	}
	if project, ok := loadDenylistFile(projectPath); ok {
		merged.Shell = append(append([]string(nil), merged.Shell...), project.Shell...)
	}
	return CompileDenylist(merged)
}

// loadDenylistFile reads and decodes a DenylistFile at path.
// Returns (file, true) on success. Returns (empty, false) if missing or malformed.
func loadDenylistFile(path string) (DenylistFile, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("guard: cannot read denylist file", "path", path, "err", err)
		}
		return DenylistFile{}, false
	}
	var df DenylistFile
	if err := json.Unmarshal(data, &df); err != nil {
		slog.Warn("guard: malformed denylist JSON, treating as absent", "path", path, "err", err)
		return DenylistFile{}, false
	}
	return df, true
}
