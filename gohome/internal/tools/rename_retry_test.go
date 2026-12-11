package tools

import (
	"errors"
	"testing"
	"time"
)

var errBusy = errors.New("busy")

func TestRenameWithRetry_RetriesThenSucceeds(t *testing.T) {
	calls := 0
	rename := func(_, _ string) error {
		calls++
		if calls < 3 {
			return errBusy
		}
		return nil
	}
	var slept []time.Duration
	err := renameWithRetry("a", "b", rename, func(err error) bool { return err == errBusy },
		func(d time.Duration) { slept = append(slept, d) })
	if err != nil || calls != 3 {
		t.Fatalf("err = %v, calls = %d, want nil and 3", err, calls)
	}
	if len(slept) != 2 || slept[1] <= slept[0] {
		t.Errorf("slept = %v, want two growing waits", slept)
	}
}

func TestRenameWithRetry_GivesUpAfterAboutHalfASecond(t *testing.T) {
	var total time.Duration
	err := renameWithRetry("a", "b", func(_, _ string) error { return errBusy },
		func(error) bool { return true }, func(d time.Duration) { total += d })
	if err != errBusy {
		t.Fatalf("err = %v, want the last error", err)
	}
	if total > 600*time.Millisecond || total < 300*time.Millisecond {
		t.Errorf("total wait = %v, want about 500 ms", total)
	}
}

func TestRenameWithRetry_OtherErrorsAreNotRetried(t *testing.T) {
	calls := 0
	err := renameWithRetry("a", "b", func(_, _ string) error { calls++; return errBusy },
		func(error) bool { return false }, func(time.Duration) { t.Error("slept") })
	if err != errBusy || calls != 1 {
		t.Errorf("err = %v, calls = %d, want one call", err, calls)
	}
}
