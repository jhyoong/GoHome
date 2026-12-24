package headless

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

// Policy is the headless approval policy: what happens to a tool call the
// guard would otherwise ask the user about.
type Policy string

const (
	PolicyDeny Policy = "deny"
	PolicyAuto Policy = "auto"
	PolicyAsk  Policy = "ask"
	PolicyYolo Policy = "yolo"
)

// ParsePolicy returns the policy named s, or an error for an unknown name.
func ParsePolicy(s string) (Policy, error) {
	switch p := Policy(s); p {
	case PolicyDeny, PolicyAuto, PolicyAsk, PolicyYolo:
		return p, nil
	}
	return "", fmt.Errorf("unknown approval policy %q (want deny, auto, ask or yolo)", s)
}

// Options configures the headless frontend.
type Options struct {
	Policy Policy
	// SudoPassword is the value of GOHOME_SUDO_PASSWORD, used for any
	// command that needs the sudo password.
	SudoPassword string
	// Stderr receives one line per refused call and per notice in
	// plain-text mode. nil (for --silent) prints neither.
	Stderr io.Writer
}

// The refusal texts are for headless runs and for background runs of the TUI.
const (
	sudoRefusedMsg   = "Refused: sudo needs a password, and nobody can enter it in this run. (Headless runs take it from GOHOME_SUDO_PASSWORD.)"
	configRefusedMsg = "Refused: writes to gohome config files or skill folders need a user decision, and nobody can answer in this run. Try a different approach."
)

func policyRefusedMsg(p Policy, reason string) string {
	if reason != "" {
		return fmt.Sprintf("Refused: this call is not allowed by the approval policy of this run (%s): %s. Try a different approach that does not need it.", p, reason)
	}
	return fmt.Sprintf("Refused: this call is not allowed by the approval policy of this run (%s). Try a different approach that does not need it.", p)
}

func refuse(msg string) guard.ApprovalDecision {
	return guard.ApprovalDecision{Outcome: guard.Refuse, Message: msg}
}

// Decide returns the decision of policy p (deny, auto or yolo) for req,
// with sudoPassword as the known password ("" when none). It is what
// RequestApproval does for those policies, so the TUI background mode uses
// the same rules. It is never called with PolicyAsk; if it is, or with an
// unknown policy, it refuses the call.
func Decide(p Policy, req guard.ApprovalRequest, sudoPassword string) guard.ApprovalDecision {
	if req.ConfigWrite {
		return refuse(configRefusedMsg)
	}
	if req.PasswordOnly {
		if sudoPassword != "" {
			return guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: sudoPassword}
		}
		return refuse(sudoRefusedMsg)
	}
	switch p {
	case PolicyYolo:
		if req.NeedsSudoPassword && sudoPassword == "" {
			return refuse(sudoRefusedMsg)
		}
		return guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: sudoPassword}
	case PolicyAuto:
		reason := req.AutoReason
		if req.AutoError != "" {
			reason = "classifier failed: " + req.AutoError
		}
		return refuse(policyRefusedMsg(PolicyAuto, reason))
	default:
		return refuse(policyRefusedMsg(p, ""))
	}
}

// RequestApproval applies the headless approval policy. In ask mode it
// forwards the request to the caller over JSONL.
func (f *Frontend) RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	pw := f.opts.SudoPassword
	if f.opts.Policy != PolicyAsk {
		return Decide(f.opts.Policy, req, pw), nil
	}
	if req.PasswordOnly && pw != "" {
		return guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: pw}, nil
	}
	return f.askCaller(ctx, req)
}

type approvalRequestLine struct {
	Type              string          `json:"type"`
	ID                string          `json:"id"`
	SessionID         string          `json:"session_id"`
	Tool              string          `json:"tool"`
	Summary           string          `json:"summary"`
	Input             json.RawMessage `json:"input"`
	NeedsSudoPassword bool            `json:"needs_sudo_password"`
	PasswordOnly      bool            `json:"password_only"`
	AutoReason        string          `json:"auto_reason"`
	AutoError         string          `json:"auto_error"`
	// Dir is the shell folder when it is not the project folder, else "".
	Dir string `json:"dir"`
}

// askCaller writes an approval_request line and waits for the matching
// approval_response.
func (f *Frontend) askCaller(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	if f.reader == nil {
		return guard.ApprovalDecision{}, errors.New("headless: ask policy needs JSONL input")
	}
	pw := f.opts.SudoPassword
	input := req.Input
	if len(input) == 0 {
		input = json.RawMessage("null")
	}
	data, err := json.Marshal(approvalRequestLine{
		Type:              "approval_request",
		ID:                req.ToolUseID,
		SessionID:         req.SessionID,
		Tool:              req.Tool,
		Summary:           req.Summary,
		Input:             input,
		NeedsSudoPassword: req.NeedsSudoPassword && pw == "",
		PasswordOnly:      req.PasswordOnly,
		AutoReason:        req.AutoReason,
		AutoError:         req.AutoError,
		Dir:               req.Dir,
	})
	if err != nil {
		return guard.ApprovalDecision{}, fmt.Errorf("headless: encode approval request: %w", err)
	}
	f.writeLine(data)

	for {
		msg, err := f.awaitResponse(ctx, "approval", req.ToolUseID)
		if err != nil {
			return guard.ApprovalDecision{}, err
		}
		switch msg.Decision {
		case "allow":
			sudo := msg.SudoPassword
			if pw != "" {
				sudo = pw
			}
			return guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: sudo}, nil
		case "deny":
			return guard.ApprovalDecision{Outcome: guard.DenyContinue}, nil
		case "deny_stop":
			return guard.ApprovalDecision{Outcome: guard.Deny}, nil
		default:
			f.emitWarning(fmt.Sprintf("unknown approval decision: %q", msg.Decision))
		}
	}
}

// awaitResponse reads stdin until a "<kind>_response" line with the given id
// arrives. user_message lines are queued for AwaitUserInput; exit cancels
// the run.
func (f *Frontend) awaitResponse(ctx context.Context, kind, id string) (inputMessage, error) {
	for {
		msg, err := f.nextMessage(ctx)
		if err != nil {
			if errors.Is(err, ErrExit) {
				f.requestExit()
			}
			return inputMessage{}, err
		}
		switch msg.Type {
		case "user_message":
			if in, ok := f.userInput(msg); ok {
				f.mu.Lock()
				f.queued = append(f.queued, in)
				f.mu.Unlock()
			}
		case kind + "_response":
			if msg.ID == id {
				return msg, nil
			}
			f.emitWarning(fmt.Sprintf("%s response id %q does not match the pending request %q", kind, msg.ID, id))
		default:
			f.emitWarning(fmt.Sprintf("unknown input type: %q", msg.Type))
		}
	}
}

// requestExit marks the exit and cancels the current run.
func (f *Frontend) requestExit() {
	f.mu.Lock()
	f.exitRequested = true
	cancel := f.cancel
	f.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
