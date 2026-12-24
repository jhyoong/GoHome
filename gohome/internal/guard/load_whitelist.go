package guard

func LoadWhitelist(globalPath, projectPath string) (*Whitelist, error) {
	global, _ := loadJSONFile[WhitelistFile](globalPath, "whitelist", "empty")
	project, _ := loadJSONFile[WhitelistFile](projectPath, "whitelist", "empty")
	return Compile(global, project, projectPath)
}
