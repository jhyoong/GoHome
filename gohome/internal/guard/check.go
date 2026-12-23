package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

// Frontend is the interface the guard engine calls when a tool use requires
// human approval.
type Frontend interface {
	// RequestApproval returns tools.ErrParked when nobody can answer now.
	// Check returns it unchanged.
	RequestApproval(ctx context.Context, req ApprovalRequest) (ApprovalDecision, error)
}

// Guard is the runtime guardrail engine that checks every tool call against
// the denylist, whitelist, and when required, prompts the frontend for approval.
type Guard struct {
	denylist   *Denylist
	whitelist  *Whitelist
	frontend   Frontend
	yolo       atomic.Bool
	auto       atomic.Bool
	classifier atomic.Pointer[Classifier]
	configDirs []string // set once at startup by SetConfigDirs
}

// NewGuard creates a Guard backed by the given Whitelist, Frontend, and Denylist.
// A nil denylist disables deny checking.
func NewGuard(wl *Whitelist, fe Frontend, dl *Denylist) *Guard {
	return &Guard{
		denylist:  dl,
		whitelist: wl,
		frontend:  fe,
	}
}

// Check decides whether the given tool call is allowed.
// Order: denylist (hard reject) -> config-dir write (always prompts) -> skill and question tools (always allowed) -> yolo -> whitelist -> auto (classifier) ->
// prompt user. Sudo commands (whitelisted, yolo or auto-allowed) still ask the
// frontend for the password.
// Each decision is written to the debug log. The sudo password is never logged.
func (g *Guard) Check(ctx context.Context, sessionID, tool string, input json.RawMessage) (Decision, error) {
	summary := summaryFor(tool, input)
	dec, err := g.check(ctx, sessionID, tool, input, summary)
	dec.Summary = summary
	if err != nil {
		slog.Debug("guard error", "session", sessionID, "tool", tool, "err", err)
		return dec, err
	}
	slog.Debug("guard decision", "session", sessionID, "tool", tool,
		"summary", dec.Summary, "allow", dec.Allow, "reason", dec.Reason,
		"deny_info", dec.DenyInfo, "saved_pattern", dec.SavedPattern)
	return dec, nil
}

func (g *Guard) check(ctx context.Context, sessionID, tool string, input json.RawMessage, summary string) (Decision, error) {
	// 1. Denylist: reject immediately, overrides everything.
	if g.denylist != nil {
		if matched, pattern := g.denylist.Denies(tool, input); matched {
			return Decision{
				Allow:    false,
				Refused:  true,
				Reason:   "denylisted",
				DenyInfo: fmt.Sprintf("command denied by denylist: matched pattern '%s'", pattern),
			}, nil
		}
	}

	req := ApprovalRequest{
		SessionID:         sessionID,
		Tool:              tool,
		Input:             input,
		Summary:           summary,
		NeedsSudoPassword: tool == "shell" && needsSudoPassword(summary),
		ToolUseID:         tools.ToolUseIDFrom(ctx),
	}
	if s := tools.SessionFrom(ctx); s != nil && s.Dir() != s.CWD() {
		req.Dir = s.Dir()
	}

	// 2. Writes to the gohome config dirs and the skill folders always prompt,
	// whatever the mode.
	// The answer is allow once at most: no whitelist rule is saved.
	if isConfigWrite(ctx, g.configDirs, tool, input) {
		req.ConfigWrite = true
		return g.promptFrontend(ctx, req)
	}

	// 3. The skill tool only returns the text of a skill found at startup, so
	// it runs in every mode without a prompt or a classifier call.
	if tool == "skill" {
		return Decision{Allow: true, Reason: "skill"}, nil
	}
	// The question tool only asks the user, who can dismiss it.
	if tool == "question" {
		return Decision{Allow: true, Reason: "question"}, nil
	}

	// 4. Yolo: allow everything. Sudo commands still ask for the password.
	if g.yolo.Load() {
		return g.allowOrAskSudo(ctx, req, Decision{Allow: true, Reason: "yolo"})
	}

	// 5. Whitelisted: allow. Sudo commands still need the password.
	if g.whitelist.Allows(tool, input) {
		return g.allowOrAskSudo(ctx, req, Decision{Allow: true, Reason: "whitelisted"})
	}

	// 6. Auto: the classifier allows safe calls. Dangerous calls and
	// classifier failures fall through to the prompt with the reason.
	if g.auto.Load() {
		out, err := g.classify(ctx, sessionID, tool, input)
		if err != nil {
			return Decision{}, err
		}
		// The user may have turned auto off while the classifier ran. Then
		// its verdict no longer counts. If yolo is now on, allow the call;
		// otherwise use the normal prompt.
		if !g.auto.Load() {
			if g.yolo.Load() {
				return g.allowOrAskSudo(ctx, req, Decision{Allow: true, Reason: "yolo"})
			}
			slog.Debug("guard auto off during classifier", "session", sessionID, "tool", tool)
			out = autoOutcome{}
		}
		if out.allow {
			return g.allowOrAskSudo(ctx, req, Decision{Allow: true, Reason: "auto_safe"})
		}
		req.AutoReason = out.reason
		req.AutoError = out.errMsg
	}

	// 7. Ask the frontend for approval. A call the classifier flagged gets no
	// suggested pattern: accepting a broad one such as rm* would skip the
	// classifier for every matching call, since the whitelist runs first.
	// A web_fetch host is narrow, and an empty one would allow every URL, so
	// web_fetch always gets its host.
	if req.AutoReason == "" || tool == "web_fetch" {
		req.SuggestedPattern = Suggest(tool, input)
	}
	return g.promptFrontend(ctx, req)
}

// promptFrontend asks the frontend about req and maps the answer to a Decision.
func (g *Guard) promptFrontend(ctx context.Context, req ApprovalRequest) (Decision, error) {
	tool := req.Tool
	slog.Debug("guard prompt", "session", req.SessionID, "tool", tool, "summary", req.Summary, "config_write", req.ConfigWrite)
	dec, err := g.frontend.RequestApproval(ctx, req)
	if err != nil {
		return Decision{}, err
	}

	switch dec.Outcome {
	case AllowOnce, AllowAlways:
		// A config write is allowed once at most; a rule that cannot be saved is allowed once.
		if dec.Outcome == AllowAlways && !req.ConfigWrite {
			err := g.whitelist.AddProject(tool, dec.SavedPattern)
			if err == nil {
				return Decision{Allow: true, Reason: "user_always", SavedPattern: dec.SavedPattern, SudoPassword: dec.SudoPassword}, nil
			}
			slog.Warn("whitelist persist failed", "err", err)
		}
		return Decision{Allow: true, Reason: "user_once", SudoPassword: dec.SudoPassword}, nil

	case Deny:
		return Decision{Allow: false, Reason: "user_denied"}, nil

	case DenySteer:
		return Decision{Allow: false, Reason: "user_denied_steer", SteerMessage: dec.SteerMessage}, nil

	case DenyContinue:
		return Decision{Allow: false, Reason: "user_denied_continue", DenyInfo: DenyContinueMsg}, nil

	case Refuse:
		return refusedDecision(dec), nil

	default:
		return Decision{Allow: false, Reason: "unknown_outcome"}, nil
	}
}

// allowOrAskSudo returns allowed. For a sudo command it first asks the
// frontend for the password, and returns allowed (with the password) only if
// the user agrees. The caller sets the Reason in allowed.
func (g *Guard) allowOrAskSudo(ctx context.Context, req ApprovalRequest, allowed Decision) (Decision, error) {
	if !req.NeedsSudoPassword {
		return allowed, nil
	}
	dec, err := g.askSudoPassword(ctx, req)
	if dec.Allow {
		dec.Reason = allowed.Reason
	}
	return dec, err
}

// askSudoPassword asks the frontend only for the sudo password of an
// allowed command. No whitelist entry is added.
func (g *Guard) askSudoPassword(ctx context.Context, req ApprovalRequest) (Decision, error) {
	req.PasswordOnly = true
	slog.Debug("guard sudo password prompt", "session", req.SessionID, "tool", req.Tool, "summary", req.Summary)
	dec, err := g.frontend.RequestApproval(ctx, req)
	if err != nil {
		return Decision{}, err
	}
	switch dec.Outcome {
	case AllowOnce, AllowAlways:
		return Decision{Allow: true, SudoPassword: dec.SudoPassword}, nil
	case Refuse:
		return refusedDecision(dec), nil
	case DenySteer:
		return Decision{Allow: false, Reason: "user_denied_steer", SteerMessage: dec.SteerMessage}, nil
	case DenyContinue:
		return Decision{Allow: false, Reason: "user_denied_continue", DenyInfo: DenyContinueMsg}, nil
	}
	return Decision{Allow: false, Reason: "user_denied"}, nil
}

func refusedDecision(dec ApprovalDecision) Decision {
	return Decision{Allow: false, Reason: "policy_refused", DenyInfo: dec.Message, Refused: true}
}

// summaryFor builds a short human-readable summary of a tool call.
func summaryFor(tool string, input json.RawMessage) string {
	var key string
	switch tool {
	case "question":
		return tools.QuestionSummary(input)
	case "shell":
		key = "command"
	case "web_search":
		key = "query"
	case "web_fetch":
		key = "url"
	case "read", "write", "edit":
		key = "path"
	default:
		return tool
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(input, &args); err == nil {
		var val string
		if err := json.Unmarshal(args[key], &val); err == nil && val != "" {
			return val
		}
	}
	return tool
}
