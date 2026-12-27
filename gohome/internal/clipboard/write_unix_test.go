//go:build !windows

package clipboard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fakeCopyTool(t *testing.T, script string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	t.Setenv("OUT", dir)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("WAYLAND_DISPLAY", "")
	name := copyCommands()[0][0]
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestWriteSendsTheText(t *testing.T) {
	dir := fakeCopyTool(t, `cat > "$OUT/text"`)
	want := strings.Repeat("some text\n", 20000)
	if err := Write(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "text")); string(got) != want {
		t.Errorf("the program got %d bytes, want %d", len(got), len(want))
	}
}

func TestWriteStopsAHangingProgram(t *testing.T) {
	dir := fakeCopyTool(t, `echo $$ > "$OUT/pid"; exec sleep 60`)
	ctx, cancel := context.WithCancel(context.Background())
	pid := 0
	go func() {
		defer cancel()
		for range 1000 {
			data, _ := os.ReadFile(filepath.Join(dir, "pid"))
			if pid, _ = strconv.Atoi(strings.TrimSpace(string(data))); pid > 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if err := Write(ctx, "text"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if pid == 0 {
		t.Fatal("the program did not start")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the program still runs: %v", err)
	}
}

func TestWriteNamesAFailingProgram(t *testing.T) {
	fakeCopyTool(t, "exit 3")
	if err := Write(context.Background(), "text"); err == nil || !strings.HasSuffix(err.Error(), ": exit status 3") {
		t.Errorf("err = %v, want the name of the program and its status", err)
	}
}
