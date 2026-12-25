//go:build unix

package tools

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestEditRefusesANamedPipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	in, _ := json.Marshal(map[string]string{"path": path, "old_string": "a", "new_string": "b"})
	done := make(chan Result, 1)
	go func() {
		res, _ := EditTool{}.Execute(t.Context(), in)
		done <- res
	}()
	select {
	case res := <-done:
		if !res.IsError || !strings.Contains(res.Content, "not a regular file") {
			t.Errorf("result = %+v, want an error about the file type", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("edit hangs on a named pipe")
	}
}
