package main

import "runtime/debug"

// versionString returns the --version output. When the binary was built
// from a git checkout, Go records the commit in the build settings; the
// short commit is appended, with "-dirty" if there were uncommitted changes.
func versionString(version string, settings []debug.BuildSetting) string {
	var rev string
	var dirty bool
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	out := "gohome " + version
	if rev == "" {
		return out
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		rev += "-dirty"
	}
	return out + " (" + rev + ")"
}

// buildSettings returns the build settings embedded in the binary, or nil.
func buildSettings() []debug.BuildSetting {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil
	}
	return info.Settings
}
