//go:build !windows

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// notifyHangup sends SIGHUP to ch.
func notifyHangup(ch chan<- os.Signal) { signal.Notify(ch, syscall.SIGHUP) }

// notifyStop sends SIGTSTP (Ctrl+Z in a normal terminal) to ch.
func notifyStop(ch chan<- os.Signal) { signal.Notify(ch, syscall.SIGTSTP) }
