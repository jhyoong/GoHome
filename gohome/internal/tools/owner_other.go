//go:build !unix

package tools

import "os"

// hardLinked is false here: hard links are not checked on this system.
func hardLinked(os.FileInfo) bool { return false }

// matchOwner does nothing here: the file's owner is not checked on this
// system.
func matchOwner(*os.File, os.FileInfo) error { return nil }
