//go:build !windows

package session

import (
	"errors"
	"syscall"
	"testing"
)

func TestLockError(t *testing.T) {
	for _, c := range []struct{ err, want error }{
		{nil, nil},
		{syscall.EWOULDBLOCK, ErrLocked},
		{syscall.ENOLCK, ErrNoLocks},
		{syscall.ENOTSUP, ErrNoLocks},
		{syscall.EOPNOTSUPP, ErrNoLocks},
		{syscall.ENOSYS, ErrNoLocks},
		{syscall.EBADF, syscall.EBADF},
	} {
		if got := lockError(c.err); !errors.Is(got, c.want) {
			t.Errorf("lockError(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
