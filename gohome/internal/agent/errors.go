package agent

import (
	"errors"
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

var ErrToolDenied = errors.New("tool call denied by user")

var ErrNoClient = errors.New("no model configured: run /config, then restart gohome")

var ErrUserCancel = errors.New("cancelled by the user")

type DeniedError struct {
	Tool    string
	Summary string
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("%s: %s %q", ErrToolDenied.Error(), e.Tool, e.Summary)
}

func (e *DeniedError) Is(target error) bool { return target == ErrToolDenied }

type ParkedError struct{ ToolUseID, ChildID string }

func (e *ParkedError) Error() string {
	if e.ChildID != "" {
		return fmt.Sprintf("%v (subagent %s)", tools.ErrParked, e.ChildID)
	}
	return fmt.Sprintf("%v (call %s)", tools.ErrParked, e.ToolUseID)
}

func (e *ParkedError) Is(target error) bool { return target == tools.ErrParked }
