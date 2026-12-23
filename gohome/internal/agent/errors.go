package agent

import (
	"errors"
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

var ErrToolDenied = errors.New("tool call denied by user")

// ErrNoClient is returned when a turn is attempted before any model is configured.
var ErrNoClient = errors.New("no model configured: run /config, then restart gohome")

// ErrUserCancel is the cancel cause of a run the user cancelled in the TUI, or
// with a cancel line in control mode. Only a run cancelled with it can be
// removed from the history (ADR-029).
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

// ParkedError is returned by Run when the run stopped at a tool call that
// waits for the user (session.Parked). It is not a failure. ChildID
// is set when the call is a subagent call whose child parked. It matches
// tools.ErrParked with errors.Is.
type ParkedError struct{ ToolUseID, ChildID string }

func (e *ParkedError) Error() string {
	if e.ChildID != "" {
		return fmt.Sprintf("%v (subagent %s)", tools.ErrParked, e.ChildID)
	}
	return fmt.Sprintf("%v (call %s)", tools.ErrParked, e.ToolUseID)
}

func (e *ParkedError) Is(target error) bool { return target == tools.ErrParked }
