//go:build unix

package tools

import (
	"context"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReadRefusesFilesThatAreNotRegular(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	for path, want := range map[string]string{
		pipe:        "not a regular file",
		"/dev/zero": "not a regular file",
		dir:         "is a directory",
	} {
		done := make(chan Result, 1)
		go func() {
			done <- runTool(t, context.Background(), &ReadTool{}, map[string]any{"path": path, "limit": 1})
		}()
		select {
		case res := <-done:
			if !res.IsError || !strings.Contains(res.Content, want) {
				t.Errorf("read %s = %+v, want an error with %q", path, res, want)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("read hangs on %s", path)
		}
	}
}
