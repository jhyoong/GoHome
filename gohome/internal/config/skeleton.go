package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// skeletonJSON returns the content of a new settings.json. It sets nothing:
// any key in a project file overrides the user value, even 0 or "", so a
// template with every key would wipe the user settings. See docs/CONFIGURATION.md for
// the keys.
func skeletonJSON() []byte {
	return []byte("{\n  \"modelConfig\": {}\n}\n")
}

// ResolveEditor returns the user's preferred editor from VISUAL or EDITOR,
// falling back to "vi" (or "notepad" on Windows). A value of only spaces
// counts as not set, so the result is never blank.
func ResolveEditor() string {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if v := os.Getenv(name); strings.TrimSpace(v) != "" {
			return v
		}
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
	err := createFile(path, func(f *os.File) error {
		_, err := f.Write(skeletonJSON())
		return err
	})
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

// createFile creates the file at path and fills it with write. When that
// fails, the file is removed. A file that exists is kept, with an error that
// matches os.ErrExist.
func createFile(path string, write func(*os.File) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(write(f), f.Close()); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}
