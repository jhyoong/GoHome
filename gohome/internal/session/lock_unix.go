//go:build !windows

package session

import (
	"errors"
	"os"
	"syscall"
)

// tryLockFile takes the lock without waiting. It returns ErrLocked when
// another open file description holds a conflicting lock.
func tryLockFile(f *os.File, exclusive bool) error {
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	return lockError(syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB))
}

// lockError returns ErrLocked or ErrNoLocks for the flock errors that mean
// so, and any other err unchanged.
func lockError(err error) error {
	switch {
	case errors.Is(err, syscall.EWOULDBLOCK):
		return ErrLocked
	case errors.Is(err, syscall.ENOLCK), errors.Is(err, syscall.ENOTSUP),
		errors.Is(err, syscall.EOPNOTSUPP), errors.Is(err, syscall.ENOSYS):
		return ErrNoLocks
	}
	return err
}

func unlockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
