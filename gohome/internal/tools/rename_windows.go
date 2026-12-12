//go:build windows

package tools

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// renameFile renames oldPath to newPath. On Windows the rename fails while
// another program (an indexer, antivirus or editor) briefly holds one of the
// files open, so it is retried for a short time.
func renameFile(oldPath, newPath string) error {
	return renameWithRetry(oldPath, newPath, os.Rename, isTransientRenameError, time.Sleep)
}

// isTransientRenameError reports whether err is the error Windows gives while
// another program holds a file open.
func isTransientRenameError(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
