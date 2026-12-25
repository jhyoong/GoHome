//go:build unix

package tools

import (
	"encoding/json"
	"os"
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
		if !res.IsError || !strings.Contains(res.Content, "not a regular file; use the shell tool") {
			t.Errorf("result = %+v, want an error about the file type", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("edit hangs on a named pipe")
	}
}

func TestReadForEditWhileThePathBecomesAPipe(t *testing.T) {
	dir := t.TempDir()
	file, pipe := filepath.Join(dir, "file"), filepath.Join(dir, "pipe")
	path, next := filepath.Join(dir, "path"), filepath.Join(dir, "next")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	for _, p := range []string{file, path} {
		if err := os.WriteFile(p, []byte("text"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stop, swapped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(swapped)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if err := os.Link([]string{pipe, file}[i%2], next); err != nil {
				t.Errorf("link: %v", err)
				return
			}
			if err := os.Rename(next, path); err != nil {
				t.Errorf("rename: %v", err)
				return
			}
		}
	}()
	defer func() { close(stop); <-swapped }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20_000 {
			if data, err := ReadForEdit(path); err == nil && string(data) != "text" {
				t.Errorf("read %q from the file", data)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the read hangs after the path became a pipe")
	}
}
