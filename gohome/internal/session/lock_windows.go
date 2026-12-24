//go:build windows

package session

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// The lock is one byte at offset 1<<32, beyond the JSON, so reads of the file
// text are not blocked by it (Windows byte-range locks are mandatory).
func lockOverlapped() *windows.Overlapped { return &windows.Overlapped{OffsetHigh: 1} }

// tryLockFile takes the lock without waiting. It returns ErrLocked when
// another handle holds a conflicting lock.
func tryLockFile(f *os.File, exclusive bool) error {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, lockOverlapped())
	switch {
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return ErrLocked
	case errors.Is(err, windows.ERROR_NOT_SUPPORTED), errors.Is(err, windows.ERROR_INVALID_FUNCTION):
		return ErrNoLocks
	}
	return err
}

func unlockFile(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, lockOverlapped())
}
