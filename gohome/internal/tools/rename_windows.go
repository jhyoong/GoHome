//go:build windows

package tools

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func renameFile(oldPath, newPath string) error {
	return renameWithRetry(oldPath, newPath, os.Rename, isTransientRenameError, time.Sleep)
}

func isTransientRenameError(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
