//go:build !windows

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// redirectStdio points fds 0, 1 and 2, and with them os.Stdin, os.Stdout and
// os.Stderr, at the null device. A write to a terminal that is gone fails, and
// on a closed pipe it ends the process.
func redirectStdio() error {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = null.Close() }()
	var errs []error
	for fd := range 3 {
		errs = append(errs, unix.Dup2(int(null.Fd()), fd))
	}
	return errors.Join(errs...)
}
