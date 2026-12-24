//go:build !unix

package tools

import "os"

func hardLinked(os.FileInfo) bool { return false }

func matchOwner(*os.File, os.FileInfo) error { return nil }
