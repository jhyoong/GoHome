//go:build windows

package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func childStartCommand(pidFile string) string {
	return fmt.Sprintf("$p = Start-Process ping.exe -ArgumentList '-n','300','127.0.0.1' -NoNewWindow -PassThru; "+
		"Set-Content -Path '%s' -Value $p.Id; ", pidFile)
}

func openChild(t *testing.T, pidFile string) windows.Handle {
	t.Helper()
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		data, err := os.ReadFile(pidFile)
		if err != nil || !strings.HasSuffix(string(data), "\n") {
			continue
		}
		pid, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
		if err != nil {
			t.Fatalf("open child process %d: %v", pid, err)
		}
		t.Cleanup(func() {
			_ = windows.TerminateProcess(h, 1)
			_ = windows.CloseHandle(h)
		})
		return h
	}
	t.Fatal("the child process did not start")
	return 0
}

func childEnds(t *testing.T, h windows.Handle, wait time.Duration) bool {
	t.Helper()
	event, err := windows.WaitForSingleObject(h, uint32(wait.Milliseconds()))
	if err != nil {
		t.Fatal(err)
	}
	return event == windows.WAIT_OBJECT_0
}

func TestShell_StopKillsChildProcesses(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		timeoutMs  int
	}{
		{"cancel", "cancelled", 120_000},
		{"timeout", "timed out", 20_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pid")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan Result, 1)
			go func() {
				done <- runTool(t, ctx, &ShellTool{}, map[string]any{
					"command":    childStartCommand(pidFile) + "Start-Sleep 300",
					"timeout_ms": tc.timeoutMs,
				})
			}()
			child := openChild(t, pidFile)
			if tc.name == "cancel" {
				cancel()
			}
			if res := <-done; !res.IsError || !strings.Contains(res.Content, tc.want) {
				t.Errorf("result = %+v, want an error with %q", res, tc.want)
			}
			if !childEnds(t, child, 10*time.Second) {
				t.Error("the child process still runs")
			}
		})
	}
}

func TestShell_BackgroundChildOutlivesACommandThatEnds(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	res := runTool(t, context.Background(), &ShellTool{}, map[string]any{
		"command": childStartCommand(pidFile),
	})
	if res.IsError {
		t.Fatalf("result = %+v", res)
	}
	if childEnds(t, openChild(t, pidFile), 0) {
		t.Error("the child process ended with the command")
	}
}
