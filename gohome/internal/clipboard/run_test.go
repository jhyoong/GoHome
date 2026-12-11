//go:build !windows

package clipboard

import (
	"context"
	"errors"
	"testing"
)

func TestRunErrorText(t *testing.T) {
	ctx := context.Background()
	if _, _, err := run(ctx, "sh", []string{"-c", "echo nothing here >&2; exit 1"}); err == nil || err.Error() != "sh: nothing here" {
		t.Errorf("with stderr: err = %v, want %q", err, "sh: nothing here")
	}
	if _, _, err := run(ctx, "sh", []string{"-c", "exit 1"}); err == nil || err.Error() != "sh: exit status 1" {
		t.Errorf("without stderr: err = %v, want %q", err, "sh: exit status 1")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := run(cancelled, "sh", []string{"-c", "exit 0"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v, want context.Canceled", err)
	}
}
