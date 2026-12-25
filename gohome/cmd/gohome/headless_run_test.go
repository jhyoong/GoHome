//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func (w *ptyWorld) headless(t *testing.T, stdout *os.File, stdin string, args ...string) (*mainProc, *bytes.Buffer) {
	t.Helper()
	cmd := w.command(args...)
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	_ = stdout.Close()
	p := &mainProc{w: w, cmd: cmd, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-p.done
	})
	return p, &stderr
}

func (p *mainProc) waitEnd(t *testing.T) syscall.WaitStatus {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(ptyWait):
		t.Fatal("the process did not end")
	}
	return p.cmd.ProcessState.Sys().(syscall.WaitStatus)
}

func pipe(t *testing.T) (r, w *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = r.Close()
		_ = w.Close()
	})
	return r, w
}

func TestHeadless_SecondSignalEndsBlockedRun(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	out, stdout := pipe(t)
	p, _ := w.headless(t, stdout, `{"type":"user_message","content":"go"}`+"\n", "--prompt", "-", "--verbose")
	text := strings.Repeat("x", 200_000)
	w.model.answer(t, sseText(text))
	r := bufio.NewReaderSize(out, 16)
	for seen := ""; !strings.HasSuffix(seen, "xxxxxxxx"); {
		b, err := r.ReadByte()
		if err != nil {
			t.Fatal(err)
		}
		seen = seen[max(len(seen)-8, 0):] + string(b)
	}

	if err := p.cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
		t.Fatalf("ended with %v after one signal, want a blocked run", p.err)
	case <-time.After(signalGrace + 300*time.Millisecond):
	}
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if st := p.waitEnd(t); !st.Signaled() || st.Signal() != syscall.SIGTERM {
		t.Errorf("ended with %v, want SIGTERM", p.err)
	}
}

func TestHeadless_FirstSignalExitCode(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	_, stdout := pipe(t)
	p, stderr := w.headless(t, stdout, "", "--prompt", "go")
	p.waitRequests(t, 1)
	if err := p.cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if st := p.waitEnd(t); st.ExitStatus() != exitInterrupted {
		t.Errorf("ended with %v, want exit code %d\n%s", p.err, exitInterrupted, stderr)
	}
}

func TestHeadless_QuickSecondSignalKillsShellCommand(t *testing.T) {
	t.Parallel()
	gaps := []time.Duration{120 * time.Microsecond, time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond}
	for i := range 3 * len(gaps) {
		gap := gaps[i%len(gaps)]
		w := newPTYWorld(t)
		_, stdout := pipe(t)
		p, stderr := w.headless(t, stdout, "", "--prompt", "go", "--yolo")
		w.model.answer(t, sseShell("t1", "echo $$ > pid.tmp && mv pid.tmp pid; sleep 60"))
		file := filepath.Join(w.cwd, "pid")
		p.waitUntil(t, "the shell command", func() bool {
			_, err := os.Stat(file)
			return err == nil
		})
		shell, err := strconv.Atoi(strings.TrimSpace(readText(t, file)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(-shell, syscall.SIGKILL) })

		if err := p.cmd.Process.Signal(syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(gap)
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
		if st := p.waitEnd(t); st.ExitStatus() != exitInterrupted {
			t.Errorf("gap %v: ended with %v, want exit code %d\n%s", gap, p.err, exitInterrupted, stderr)
		}
		if err := syscall.Kill(shell, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("gap %v: the shell command still runs (%v)", gap, err)
		}
	}
}
