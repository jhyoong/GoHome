package agent

import (
	"errors"
	"fmt"
)

var ErrToolDenied = errors.New("tool call denied by user")

// ErrNoClient is returned when a turn is attempted before any model is configured.
var ErrNoClient = errors.New("no model configured: run /config, then restart gohome")

// ErrUserCancel is the cancel cause of a run the user cancelled in the TUI.
// Only a run cancelled with it can be removed from the history (ADR-029).
var ErrUserCancel = errors.New("cancelled by the user")

// DeniedError is returned by Run when the user denied a tool call and stopped
// the run. It matches ErrToolDenied with errors.Is.
type DeniedError struct {
	Tool    string
	Summary string
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("%s: %s %q", ErrToolDenied.Error(), e.Tool, e.Summary)
}

func (e *DeniedError) Is(target error) bool { return target == ErrToolDenied }
