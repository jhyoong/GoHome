package guard

import "encoding/json"

// ApprovalOutcome is the decision returned by the Frontend for a pending tool call.
type ApprovalOutcome string

const (
	AllowOnce   ApprovalOutcome = "allow_once"
	AllowAlways ApprovalOutcome = "allow_always"
	Deny        ApprovalOutcome = "deny"
	DenySteer   ApprovalOutcome = "deny_steer"
)

// ApprovalRequest is sent to the Frontend when a tool call is not whitelisted,
// and also for whitelisted sudo shell commands (PasswordOnly), which still need
// the sudo password.
type ApprovalRequest struct {
	SessionID         string
	Tool              string
	Input             json.RawMessage
	Summary           string
	SuggestedPattern  string
	NeedsSudoPassword bool
	// PasswordOnly means the command is already whitelisted; the frontend
	// only collects the sudo password. AllowOnce (or AllowAlways) runs it
	// with the password; any other outcome blocks it.
	PasswordOnly bool
	// AutoReason is set in auto mode when the classifier flagged the call or
	// failed: the classifier reason, or the failure text. Empty otherwise.
	AutoReason string
}

// ApprovalDecision is the response from the Frontend for a pending tool call.
type ApprovalDecision struct {
	Outcome      ApprovalOutcome
	SavedPattern string
	SteerMessage string
	SudoPassword string
}

// Decision is the final result of Guard.Check(), consumed by the agent.
type Decision struct {
	Allow        bool
	Reason       string
	SteerMessage string
	SavedPattern string
	SudoPassword string
	DenyInfo     string
}
