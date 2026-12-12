//go:build !windows

package tools

import "os"

// renameFile renames oldPath to newPath. Systems other than Windows do not
// need a retry.
func renameFile(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}
