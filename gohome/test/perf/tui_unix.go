//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	quietFor   = 1500 * time.Millisecond
	loadLimit  = 2 * time.Minute
	scrollKeys = 100
	keyEvery   = 50 * time.Millisecond
	pageUp     = "\x1b[5~"
	pageDown   = "\x1b[6~"
	ctrlC      = "\x03"
)

func (b *bench) tui(ctx context.Context) error {
	term, err := openTerminal(40, 120)
	if err != nil {
		return fmt.Errorf("open a terminal: %w", err)
	}
	defer term.close()
	cmd := b.command("--session", b.sessionID)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = term.slave, term.slave, term.slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	mon := b.watch("tui", cmd.Process.Pid)
	defer func() {
		mon.finish()
		term.send(ctrlC)
		time.Sleep(200 * time.Millisecond)
		term.send(ctrlC)
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
			b.problem("the TUI did not quit")
		}
	}()

	r := &tuiResult{scrollKeys: 2 * scrollKeys}
	start := time.Now()
	drawn, err := term.waitQuiet(ctx, exited)
	if err != nil {
		return fmt.Errorf("the TUI did not load the session: %w", err)
	}
	r.load, r.loadCPU = drawn.Sub(start), mon.sample().cpu

	before, idleStart := mon.sample().cpu, time.Now()
	if err := sleep(ctx, b.opt.idle); err != nil {
		return err
	}
	r.idleCPU = percent(mon.sample().cpu-before, time.Since(idleStart))

	before = mon.sample().cpu
	for _, key := range []string{pageUp, pageDown} {
		for range scrollKeys {
			term.send(key)
			time.Sleep(keyEvery)
		}
	}
	if _, err := term.waitQuiet(ctx, exited); err != nil {
		return fmt.Errorf("the TUI did not finish scrolling: %w", err)
	}
	r.scrollCPU = mon.sample().cpu - before

	replies, err := b.countReplies()
	if err != nil {
		return err
	}
	before, start = mon.sample().cpu, time.Now()
	term.send("Explain in about 300 words what you read so far. Use no tools.")
	time.Sleep(keyEvery)
	term.send("\r")
	for now := replies; now == replies; {
		if time.Since(start) > b.opt.stepTimeout {
			return errors.New("the TUI got no reply")
		}
		if err := sleep(ctx, sampleEvery); err != nil {
			return err
		}
		if now, err = b.countReplies(); err != nil {
			return err
		}
	}
	r.reply, r.replyCPU = time.Since(start), mon.sample().cpu-before
	b.tuiRun = r
	fmt.Printf("%-8s loaded in %.1fs, idle CPU %.1f%%, reply in %.1fs\n", "tui", r.load.Seconds(), r.idleCPU, r.reply.Seconds())
	return nil
}

func (b *bench) countReplies() (int, error) {
	path, err := b.sessionFile()
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(path)
	return bytes.Count(data, []byte(`{"type":"assistant_message"`)), err
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

type terminal struct {
	fd      int
	slave   *os.File
	stop    chan struct{}
	stopped chan struct{}
	output  chan time.Time
}

func openTerminal(rows, cols uint16) (*terminal, error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	name, err := unlockTerminal(fd)
	if err != nil {
		return nil, errors.Join(err, unix.Close(fd))
	}
	slave, err := os.OpenFile(name, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, errors.Join(err, unix.Close(fd))
	}
	t := &terminal{fd: fd, slave: slave, stop: make(chan struct{}), stopped: make(chan struct{}), output: make(chan time.Time, 1)}
	go t.read()
	return t, unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: rows, Col: cols})
}

func (t *terminal) read() {
	defer close(t.stopped)
	buf := make([]byte, 64<<10)
	for {
		select {
		case <-t.stop:
			return
		default:
		}
		if n, _ := unix.Read(t.fd, buf); n <= 0 {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		select {
		case <-t.output:
		default:
		}
		t.output <- time.Now()
	}
}

func (t *terminal) send(s string) { _, _ = unix.Write(t.fd, []byte(s)) }

func (t *terminal) close() {
	close(t.stop)
	<-t.stopped
	_ = t.slave.Close()
	_ = unix.Close(t.fd)
}

// waitQuiet returns the time of the last output.
func (t *terminal) waitQuiet(ctx context.Context, exited <-chan struct{}) (time.Time, error) {
	limit := time.After(loadLimit)
	var last time.Time
	for {
		var quiet <-chan time.Time
		if !last.IsZero() {
			quiet = time.After(quietFor)
		}
		select {
		case last = <-t.output:
		case <-quiet:
			return last, nil
		case <-exited:
			return last, errors.New("gohome ended")
		case <-limit:
			return last, errors.New("the screen keeps changing, or stays empty")
		case <-ctx.Done():
			return last, ctx.Err()
		}
	}
}
