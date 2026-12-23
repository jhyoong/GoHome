package guard

import (
	"encoding/json"
	"errors"
)

// ErrParked is returned by Frontend.RequestApproval when nobody can answer
// now. The agent then ends the run at this call, and a later gohome process
// asks again and carries on from it. Check returns it unchanged.
var ErrParked = errors.New("parked: the tool call waits for the user's approval")

// ApprovalOutcome is the decision returned by the Frontend for a pending tool call.
type ApprovalOutcome string

const (
	AllowOnce   ApprovalOutcome = "allow_once"
	AllowAlways ApprovalOutcome = "allow_always"
	Deny        ApprovalOutcome = "deny"
	DenySteer   ApprovalOutcome = "deny_steer"
	// DenyContinue denies the call and tells the model to try another approach.
	DenyContinue ApprovalOutcome = "deny_continue"
	// Refuse is a policy refusal (for example headless mode); the decision
	// carries ApprovalDecision.Message.
	Refuse ApprovalOutcome = "refuse"
)

// DenyContinueMsg is the tool result text for a DenyContinue outcome.
const DenyContinueMsg = "The user denied this call. This was a user decision. Try a different approach."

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
	// AutoReason is the classifier's reason when it flagged the call as
	// dangerous in auto mode. It comes from the model, so frontends must not
	// show it as their own text. Empty otherwise.
	AutoReason string
	// AutoError says why auto mode could not judge the call (the classifier
	// failed or none is configured). Empty otherwise.
	AutoError string
	// Dir is the session's shell folder when it is not the project folder,
	// and "" otherwise. Shell calls and relative paths use it.
	Dir string
	// ToolUseID is the ID of the tool_use block being checked.
	ToolUseID string
	// ConfigWrite marks a write to gohome config; AllowAlways is treated as
	// AllowOnce so no whitelist entry is saved.
	ConfigWrite bool
}

// ApprovalDecision is the response from the Frontend for a pending tool call.
type ApprovalDecision struct {
	Outcome      ApprovalOutcome
	SavedPattern string
	SteerMessage string
	SudoPassword string
	// Message is the refusal text, used with Refuse.
	Message string
}

// Decision is the final result of Guard.Check(), consumed by the agent.
type Decision struct {
	Allow        bool
	Reason       string
	SteerMessage string
	SavedPattern string
	SudoPassword string
	DenyInfo     string
	// Refused is true for a policy refusal (denylist or Refuse outcome).
	Refused bool
	// Summary is the short summary of the call, set on every decision.
	Summary string
}
