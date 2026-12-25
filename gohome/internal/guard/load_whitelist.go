package guard

import (
	"log/slog"
	"slices"
)

func LoadWhitelist(globalPath, projectPath string) *Whitelist {
	var warnings []string
	load := func(path string) WhitelistFile {
		file, _, err := loadJSONFile[WhitelistFile](path)
		if err != nil {
			slog.Warn("guard: whitelist file skipped", "err", err)
			warnings = append(warnings, "whitelist file skipped: "+err.Error())
		}
		return file
	}
	global, project := load(globalPath), load(projectPath)
	wl := Compile(global, project, projectPath)
	wl.warnings = slices.Concat(warnings, wl.warnings)
	return wl
}
