//go:build unix

package skills

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestLoad_NotRegularFile checks that a SKILL.md swapped for a FIFO after
// startup gives an error at once. Reading a FIFO would block the agent.
func TestLoad_NotRegularFile(t *testing.T) {
	proj := t.TempDir()
	dir := writeSkill(t, proj, "x", skillFile("description: d"))
	s := Scan(proj, "", nil)
	path := filepath.Join(dir, "SKILL.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Skip("mkfifo:", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.Load("x")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("err = %v, want a not-a-regular-file error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Load blocked on a FIFO")
	}
}
