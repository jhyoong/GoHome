package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// SkeletonJSON returns the content of a new settings.json. It sets nothing:
// any key in a project file overrides the user value, even 0 or "", so a
// template with every key would wipe the user settings. See README.md for
// the keys.
func SkeletonJSON() []byte {
	return []byte("{\n  \"modelConfig\": {}\n}\n")
}

// ResolveEditor returns the user's preferred editor from VISUAL or EDITOR,
// falling back to "vi" (or "notepad" on Windows).
func ResolveEditor() string {
	if v := os.Getenv("VISUAL"); v != "" {
		return v
	}
	if v := os.Getenv("EDITOR"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		return "notepad"
	}
	return "vi"
}

// EnsureConfigFile creates a settings file with skeleton content if it does
// not already exist. Parent directories are created as needed.
func EnsureConfigFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, SkeletonJSON(), 0o600)
}
