package guard

// LoadWhitelist reads both whitelist.json files, merges them, and returns a
// compiled Whitelist ready for use.
//
// Rules:
//   - A missing file is not an error; it is treated as an empty WhitelistFile.
//   - A malformed JSON file is logged via slog.Warn and treated as empty.
//   - projectPath is forwarded to Compile so that AddProject can persist entries.
func LoadWhitelist(globalPath, projectPath string) (*Whitelist, error) {
	global, _ := loadJSONFile[WhitelistFile](globalPath, "whitelist", "empty")
	project, _ := loadJSONFile[WhitelistFile](projectPath, "whitelist", "empty")
	return Compile(global, project, projectPath)
}
