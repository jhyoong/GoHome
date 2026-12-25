// Package guard approves or blocks tool calls.
package guard

import "encoding/json"

type ApprovalOutcome string

const (
	AllowOnce    ApprovalOutcome = "allow_once"
	AllowAlways  ApprovalOutcome = "allow_always"
	Deny         ApprovalOutcome = "deny"
	DenySteer    ApprovalOutcome = "deny_steer"
	DenyContinue ApprovalOutcome = "deny_continue"
	Refuse       ApprovalOutcome = "refuse"
)

const DenyContinueMsg = "The user denied this call. This was a user decision. Try a different approach."

type ApprovalRequest struct {
	SessionID         string
	Tool              string
	Input             json.RawMessage
	Summary           string
	SuggestedPattern  string
	PatternWarning    string
	NeedsSudoPassword bool
	PasswordOnly      bool
	AutoReason        string
	AutoError         string
	Dir               string
	ToolUseID         string
	ConfigWrite       bool
}

type ApprovalDecision struct {
	Outcome      ApprovalOutcome
	SavedPattern string
	EveryURL     bool
	SteerMessage string
	SudoPassword string
	Message      string
}

type Decision struct {
	Allow        bool
	Reason       string
	SteerMessage string
	SavedPattern string
	SudoPassword string
	SaveError    error
	DenyInfo     string
	Refused      bool
	Summary      string
}
