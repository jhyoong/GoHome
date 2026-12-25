// Package sessiontest writes session files for tests.
package sessiontest

import (
	"path/filepath"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func OpenWriter(t *testing.T, path string) *session.Writer {
	t.Helper()
	w, err := session.OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func HoldLock(t *testing.T, path string, info session.LockInfo) *session.Lock {
	t.Helper()
	l, err := session.TryLock(path, info)
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	t.Cleanup(func() { _ = l.Release() })
	return l
}

func CheckLive(t *testing.T, path string, want bool) {
	t.Helper()
	if _, live, err := session.ReadLock(path); err != nil || live != want {
		t.Errorf("lock of %s: live = %v (err %v), want %v", filepath.Base(path), live, err, want)
	}
}
