// Package sessiontest holds helpers for tests that write session files.
package sessiontest

import (
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// OpenWriter opens a session writer at path and fails the test if it cannot.
// The writer is closed when the test ends.
func OpenWriter(t *testing.T, path string) *session.Writer {
	t.Helper()
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// HoldLock takes the lock of the session at path, as another gohome process
// would, with info in the lock file. It is released when the test ends.
func HoldLock(t *testing.T, path string, info session.LockInfo) *session.Lock {
	t.Helper()
	l, err := session.TryLock(path, info)
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	t.Cleanup(func() { _ = l.Release() })
	return l
}

// CheckLive checks whether some process holds the lock of the session at path.
func CheckLive(t *testing.T, path string, want bool) {
	t.Helper()
	if _, live, err := session.ReadLock(path); err != nil || live != want {
		t.Errorf("lock of %s: live = %v (err %v), want %v", filepath.Base(path), live, err, want)
	}
}
