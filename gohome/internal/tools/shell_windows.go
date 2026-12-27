//go:build windows

package tools

import (
	"errors"
	"log/slog"
	"os"
	"os/exec"

	"golang.org/x/sys/windows"
)

type processTree struct{ job windows.Handle }

func isolateProcessTree(cmd *exec.Cmd) processTree {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		slog.Warn("shell: a timeout can leave child processes", "err", err)
		return processTree{}
	}
	cmd.Cancel = func() error {
		if err := cmd.Process.Kill(); err != nil {
			return err
		}
		if err := windows.TerminateJobObject(job, 1); err != nil {
			slog.Warn("shell: cannot stop the child processes", "err", err)
		}
		return nil
	}
	return processTree{job: job}
}

func (t processTree) add(p *os.Process) {
	if t.job == 0 {
		return
	}
	var assignErr error
	err := p.WithHandle(func(h uintptr) {
		assignErr = windows.AssignProcessToJobObject(t.job, windows.Handle(h))
	})
	if err = errors.Join(err, assignErr); err != nil {
		slog.Warn("shell: a timeout can leave child processes", "err", err)
	}
}

func (t processTree) close() {
	if t.job != 0 {
		_ = windows.CloseHandle(t.job)
	}
}
