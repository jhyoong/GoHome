// Package sessiontest holds helpers for tests that write session files.
package sessiontest

import (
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
