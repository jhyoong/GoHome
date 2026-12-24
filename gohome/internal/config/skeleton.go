package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func skeletonJSON() []byte {
	return []byte("{\n  \"modelConfig\": {}\n}\n")
}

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
