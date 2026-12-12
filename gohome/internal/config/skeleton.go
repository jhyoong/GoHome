package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// skeletonJSON returns the content of a new settings.json. It sets nothing:
// any key in a project file overrides the user value, even 0 or "", so a
// template with every key would wipe the user settings. See README.md for
// the keys.
func skeletonJSON() []byte {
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
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// O_EXCL: a file created since the last check is kept.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(skeletonJSON()); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
