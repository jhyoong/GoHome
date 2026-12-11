//go:build windows

package guard

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockFile takes an exclusive lock on 1 byte at offset 0. That is enough
// because every gohome process locks the same byte, and it waits until another
// process releases it. Windows byte-range locks are mandatory, so another
// reader of the file can get a lock violation while a save holds the lock.
func lockFile(f *os.File) error {
	ol := new(windows.Overlapped)
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ol)
}

func unlockFile(f *os.File) error {
	ol := new(windows.Overlapped)
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, ol)
}
