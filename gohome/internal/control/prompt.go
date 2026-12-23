package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/headless"
	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// prompt is an approval or a question that waits for the caller.
type prompt struct {
	id       string
	approval *guard.ApprovalRequest // nil for a question
	question []tools.Question
	// result is buffered and gets one value, from the one who closes the
	// prompt. So an answer and a park cannot both count.
	result chan promptResult
}

// promptResult is what closed a prompt: an answer, or err.
type promptResult struct {
	decision guard.ApprovalDecision
	answers  []tools.Answer
	err      error
}

// ask opens p, writes line and waits for the result. Without a caller the call
// parks. A cancelled run always gives the error of ctx.
func (f *Frontend) ask(ctx context.Context, p *prompt, line any) promptResult {
	p.result = make(chan promptResult, 1)
	f.mu.Lock()
	switch {
	case ctx.Err() != nil: // a prompt nobody waits for must not be shown
		f.mu.Unlock()
		return promptResult{err: ctx.Err()}
	case f.isGone():
		f.parking = true
		f.mu.Unlock()
		return promptResult{err: tools.ErrParked}
	}
	f.prompt = p
	f.Line(line)
	f.mu.Unlock()

	select {
	case r := <-p.result:
		if err := ctx.Err(); err != nil {
			return promptResult{err: err}
		}
		return r
	case <-ctx.Done():
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prompt == p {
		f.prompt = nil
	}
	return promptResult{err: ctx.Err()}
}

// closePrompt ends the open prompt with r. The caller holds mu.
func (f *Frontend) closePrompt(r promptResult) {
	f.prompt.result <- r
	f.prompt = nil
}

// parkPrompt parks the call of the open prompt. The caller holds mu.
func (f *Frontend) parkPrompt() {
	f.parking = true
	f.closePrompt(promptResult{err: tools.ErrParked})
}

// answerPrompt checks an answer against the open prompt. A refused answer
// leaves the prompt open.
func (f *Frontend) answerPrompt(msg inputLine) (func(), *refusal) {
	p := f.prompt
	if p == nil || p.id != msg.ID || (p.approval != nil) != (msg.Type == "approval_response") {
		return nil, &refusal{codeStale, "that prompt is not open"}
	}
	var r promptResult
	var refused *refusal
	if p.approval != nil {
		r.decision, refused = f.approvalAnswer(*p.approval, msg)
	} else {
		r, refused = questionAnswer(p.question, msg)
	}
	if refused != nil {
		return nil, refused
	}
	return func() { f.closePrompt(r) }, nil
}

// approvalRequestLine is the line of --prompt - with --approve=ask, plus the
// last two fields.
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
	Dir               string          `json:"dir"` // "" for the project folder
	SuggestedPattern  string          `json:"suggested_pattern"`
	CanAllowAlways    bool            `json:"can_allow_always"`
}

// RequestApproval implements agent.Frontend and guard.Frontend. It asks the
// caller, and returns tools.ErrParked when the caller is gone. A call that only
// needs a password gohome has is allowed without asking.
func (f *Frontend) RequestApproval(ctx context.Context, req guard.ApprovalRequest) (guard.ApprovalDecision, error) {
	if err := ctx.Err(); err != nil {
		return guard.ApprovalDecision{Outcome: guard.Deny}, err
	}
	if req.PasswordOnly && f.sudoPassword != "" {
		return guard.ApprovalDecision{Outcome: guard.AllowOnce, SudoPassword: f.sudoPassword}, nil
	}
	input := req.Input
	if len(input) == 0 {
		input = json.RawMessage("null")
	}
	if !json.Valid(input) { // the line could not be written, and nobody would answer
		return guard.ApprovalDecision{Outcome: guard.Deny}, errors.New("control: the input of the call is not valid JSON")
	}
	r := f.ask(ctx, &prompt{id: req.ToolUseID, approval: &req}, approvalRequestLine{
		Type:              "approval_request",
		ID:                req.ToolUseID,
		SessionID:         req.SessionID,
		Tool:              req.Tool,
		Summary:           req.Summary,
		Input:             input,
		NeedsSudoPassword: f.asksPassword(req),
		PasswordOnly:      req.PasswordOnly,
		AutoReason:        req.AutoReason,
		AutoError:         req.AutoError,
		Dir:               req.Dir,
		SuggestedPattern:  req.SuggestedPattern,
		CanAllowAlways:    noRuleReason(req) == "",
	})
	if r.err != nil {
		return guard.ApprovalDecision{Outcome: guard.Deny}, r.err
	}
	return r.decision, nil
}

// asksPassword reports whether the caller has to send the sudo password.
func (f *Frontend) asksPassword(req guard.ApprovalRequest) bool {
	return req.NeedsSudoPassword && f.sudoPassword == ""
}

// noRuleReason says why no whitelist rule can be saved for req, or "".
func noRuleReason(req guard.ApprovalRequest) string {
	switch {
	case req.ConfigWrite:
		return "allow_always is not possible for gohome config or skill files"
	case req.PasswordOnly:
		return "the call is already allowed and only needs the password: use allow"
	case req.NeedsSudoPassword && req.SuggestedPattern == "":
		// The pattern of a sudo command cannot be changed (see savedRule).
		return "allow_always is not possible for this command"
	}
	return ""
}

// approvalAnswer turns an approval_response into a decision, or refuses it.
func (f *Frontend) approvalAnswer(req guard.ApprovalRequest, msg inputLine) (guard.ApprovalDecision, *refusal) {
	var dec guard.ApprovalDecision
	switch msg.Decision {
	case "allow":
		dec.Outcome = guard.AllowOnce
	case "allow_always":
		rule, refused := savedRule(req, msg)
		if refused != nil {
			return dec, refused
		}
		dec.Outcome, dec.SavedPattern = guard.AllowAlways, rule
	case "deny":
		return guard.ApprovalDecision{Outcome: guard.DenyContinue}, nil
	case "deny_steer":
		// The guard reads an empty message as deny and stop.
		if strings.TrimSpace(msg.Content) == "" {
			return dec, invalid("deny_steer needs a message in content")
		}
		return guard.ApprovalDecision{Outcome: guard.DenySteer, SteerMessage: msg.Content}, nil
	case "deny_stop":
		return guard.ApprovalDecision{Outcome: guard.Deny}, nil
	default:
		return dec, invalid("decision must be allow, allow_always, deny, deny_steer or deny_stop")
	}

	if f.asksPassword(req) && msg.SudoPassword == "" {
		return dec, invalid("the command needs sudo_password")
	}
	// Only a sudo command gets the password: the shell tool would try it out
	// before any other command too.
	if req.NeedsSudoPassword {
		dec.SudoPassword = msg.SudoPassword
		if f.sudoPassword != "" {
			dec.SudoPassword = f.sudoPassword
		}
	}
	return dec, nil
}

// savedRule returns the whitelist rule of an allow_always answer. As in the
// TUI, a shell pattern or a host can be changed, but not the pattern of a sudo
// command, and for other tools the rule is the whole tool. Unlike in the TUI,
// web_fetch needs a host: without one the rule would allow every URL, and
// nothing in the request tells the caller so.
func savedRule(req guard.ApprovalRequest, msg inputLine) (string, *refusal) {
	if reason := noRuleReason(req); reason != "" {
		return "", invalid(reason)
	}
	takesPattern := req.Tool == "shell" || req.Tool == "web_fetch"
	pattern := msg.Pattern
	switch {
	case pattern == "":
		pattern = req.SuggestedPattern
		if pattern == "" && takesPattern {
			return "", invalid("there is no suggested pattern for this call: send one in pattern")
		}
	case req.NeedsSudoPassword && pattern != req.SuggestedPattern:
		return "", invalid("the pattern of a sudo command cannot be changed")
	case !takesPattern:
		return "", invalid(fmt.Sprintf("allow_always allows every %s call and takes no pattern", req.Tool))
	}
	rule, warning, err := guard.NormalizeRule(req.Tool, pattern)
	if err != nil {
		return "", invalid(err.Error())
	}
	// The suggested pattern is narrow by design. The TUI does not warn about it.
	if warning != "" && pattern != req.SuggestedPattern && !msg.AllowBroad {
		return "", &refusal{codeBroad, warning}
	}
	return rule, nil
}

type questionRequestLine struct {
	Type      string           `json:"type"`
	ID        string           `json:"id"`
	SessionID string           `json:"session_id"`
	Questions []tools.Question `json:"questions"`
}

// AskUser implements tools.Asker. It asks the caller, and returns
// tools.ErrParked when the caller is gone.
func (f *Frontend) AskUser(ctx context.Context, req tools.QuestionRequest) ([]tools.Answer, error) {
	r := f.ask(ctx, &prompt{id: req.ToolUseID, question: req.Questions}, questionRequestLine{
		Type:      "question_request",
		ID:        req.ToolUseID,
		SessionID: req.SessionID,
		Questions: req.Questions,
	})
	return r.answers, r.err
}

// questionAnswer turns a question_response into a result, or refuses it.
func questionAnswer(questions []tools.Question, msg inputLine) (promptResult, *refusal) {
	switch msg.Decision {
	case "":
		answers, err := headless.CheckAnswers(questions, msg.Answers)
		if err != nil {
			return promptResult{}, invalid(err.Error())
		}
		return promptResult{answers: answers}, nil
	case "deny_stop":
		return promptResult{err: tools.ErrStopRun}, nil
	}
	return promptResult{}, invalid("decision must be deny_stop, or left out with answers")
}
