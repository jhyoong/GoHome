//go:build windows

package session

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// The lock is one byte at offset 1<<32, beyond the JSON, so reads of the file
// text are not blocked by it (Windows byte-range locks are mandatory).
const (
	lockOffsetLow  = 0
	lockOffsetHigh = 1
)

func lockOverlapped() *windows.Overlapped {
	return &windows.Overlapped{Offset: lockOffsetLow, OffsetHigh: lockOffsetHigh}
}

// tryLockFile takes the lock without waiting. It returns ErrLocked when
// another handle holds a conflicting lock.
func tryLockFile(f *os.File, exclusive bool) error {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, lockOverlapped())
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrLocked
	}
	return err
}

func unlockFile(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, lockOverlapped())
}
