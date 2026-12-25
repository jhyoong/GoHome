//go:build !windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func rerun(t *testing.T, name string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+name+"$")
	cmd.Env = append(os.Environ(), "GOHOME_TEST_CHILD=1")
	return cmd
}

func isRerun() bool { return os.Getenv("GOHOME_TEST_CHILD") == "1" }

func TestRedirectStdio_WritesSucceed(t *testing.T) {
	if isRerun() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		if err := redirectStdio(""); err != nil {
			os.Exit(3)
		}
		null, err := os.Stat(os.DevNull)
		if err != nil {
			os.Exit(4)
		}
		for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
			if st, err := f.Stat(); err != nil || !os.SameFile(st, null) {
				os.Exit(5)
			}
		}
		if _, err := fmt.Println("out"); err != nil {
			os.Exit(6)
		}
		if _, err := fmt.Fprintln(os.Stderr, "err"); err != nil {
			os.Exit(7)
		}
		os.Exit(0)
	}
	cmd := rerun(t, "TestRedirectStdio_WritesSucceed")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = stdout.Close()
	_ = stderr.Close()
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Errorf("child: %v (exit 3 to 7: see the child part of this test)", err)
	}
}

func TestSignalWatch_Background(t *testing.T) {
	if isRerun() {
		cancelled := make(chan struct{}, 8)
		w := watchSignals(func() { cancelled <- struct{}{} }, func() {})
		w.catchStop()
		stops := make(chan os.Signal, 1)
		notifyStop(stops)
		for range 3 {
			_ = syscall.Kill(os.Getpid(), syscall.SIGHUP)
			_ = syscall.Kill(os.Getpid(), syscall.SIGTSTP)
			time.Sleep(20 * time.Millisecond)
		}
		select {
		case <-stops:
		case <-time.After(5 * time.Second):
			fmt.Println("SIGTSTP was not caught")
		}
		if !w.hungUp() {
			fmt.Println("SIGHUP was not recorded")
		}
		if out, _ := exec.Command("sh", "-c", "kill -HUP $$; echo ignored").Output(); strings.Contains(string(out), "ignored") {
			fmt.Println("a child ignores SIGHUP")
		}
		for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
			_ = syscall.Kill(os.Getpid(), sig)
			select {
			case <-cancelled:
			case <-time.After(5 * time.Second):
				fmt.Println(sig, "did not cancel")
			}
		}
		w.close()
		fmt.Println("child done")
		os.Exit(0)
	}
	out, err := rerun(t, "TestSignalWatch_Background").CombinedOutput()
	if err != nil || string(out) != "child done\n" {
		t.Errorf("child: %v, output %q; want only \"child done\"", err, out)
	}
}

func TestRedirectStdio_PanicGoesToLog(t *testing.T) {
	if isRerun() {
		if err := redirectStdio(os.Getenv("GOHOME_TEST_LOG")); err != nil {
			os.Exit(3)
		}
		fmt.Println("stdout text")
		go func() { panic("background boom") }()
		time.Sleep(10 * time.Second)
		os.Exit(4)
	}
	log := t.TempDir() + "/x.log"
	if err := os.WriteFile(log, []byte("first line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := rerun(t, "TestRedirectStdio_PanicGoesToLog")
	cmd.Env = append(cmd.Env, "GOHOME_TEST_LOG="+log)
	if err := cmd.Run(); err == nil {
		t.Error("the child did not panic")
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.HasPrefix(got, "first line\n") || !strings.Contains(got, "panic: background boom") || !strings.Contains(got, "goroutine ") {
		t.Errorf("log = %q, want the first line, the panic and its stack", got)
	}
	if strings.Contains(got, "stdout text") {
		t.Errorf("log = %q has text from stdout", got)
	}
}
