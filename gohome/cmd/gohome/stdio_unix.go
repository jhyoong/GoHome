//go:build !windows

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func redirectStdio(logPath string) error {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = null.Close() }()
	var errs []error
	for fd := range 3 {
		errs = append(errs, unix.Dup2(int(null.Fd()), fd))
	}
	if logPath != "" {
		log, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		defer func() { _ = log.Close() }()
		errs = append(errs, unix.Dup2(int(log.Fd()), 2))
	}
	return errors.Join(errs...)
}
