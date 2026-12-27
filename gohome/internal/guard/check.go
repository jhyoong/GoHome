package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/jhyoong/GoHome/gohome/internal/tools"
)

type Frontend interface {
	RequestApproval(ctx context.Context, req ApprovalRequest) (ApprovalDecision, error)
}

type Guard struct {
	denylist   *Denylist
	whitelist  *Whitelist
	frontend   Frontend
	yolo       atomic.Bool
	auto       atomic.Bool
	classifier atomic.Pointer[Classifier]
	configDirs []string
}

func NewGuard(wl *Whitelist, fe Frontend, dl *Denylist, configDirs ...string) *Guard {
	return &Guard{
		denylist:   dl,
		whitelist:  wl,
		frontend:   fe,
		configDirs: resolveConfigDirs(configDirs),
	}
}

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
	if g.denylist != nil {
		if matched, pattern := g.denylist.Denies(tool, input); matched {
			info := "command denied by the built-in denylist"
			if !slices.Contains(DefaultDenyPatterns, pattern) {
				info = fmt.Sprintf("command denied by denylist: matched pattern '%s'", pattern)
			}
			return Decision{
				Allow:    false,
				Refused:  true,
				Reason:   "denylisted",
				DenyInfo: info,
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

	if isConfigWrite(ctx, g.configDirs, tool, input) {
		req.ConfigWrite = true
		return g.promptFrontend(ctx, req)
	}

	if tool == "skill" {
		return Decision{Allow: true, Reason: "skill"}, nil
	}
	if tool == "question" {
		return Decision{Allow: true, Reason: "question"}, nil
	}

	if g.yolo.Load() {
		return g.allowOrAskSudo(ctx, req, Decision{Allow: true, Reason: "yolo"})
	}

	if g.whitelist.Allows(tool, input) {
		return g.allowOrAskSudo(ctx, req, Decision{Allow: true, Reason: "whitelisted"})
	}

	if g.auto.Load() {
		out, err := g.classify(ctx, sessionID, tool, input)
		if err != nil {
			return Decision{}, err
		}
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

	if req.AutoReason == "" || tool == "web_fetch" {
		req.SuggestedPattern, req.PatternWarning = Suggest(tool, input)
	}
	return g.promptFrontend(ctx, req)
}

func (g *Guard) promptFrontend(ctx context.Context, req ApprovalRequest) (Decision, error) {
	tool := req.Tool
	slog.Debug("guard prompt", "session", req.SessionID, "tool", tool, "summary", req.Summary, "config_write", req.ConfigWrite)
	dec, err := g.frontend.RequestApproval(ctx, req)
	if err != nil {
		return Decision{}, err
	}
	if !req.NeedsSudoPassword {
		dec.SudoPassword = ""
	}

	switch dec.Outcome {
	case AllowOnce, AllowAlways:
		once := Decision{Allow: true, Reason: "user_once", SudoPassword: dec.SudoPassword}
		if dec.Outcome == AllowAlways && !req.ConfigWrite {
			err := g.saveRule(tool, dec)
			if err == nil {
				return Decision{Allow: true, Reason: "user_always", SavedPattern: dec.SavedPattern, SudoPassword: dec.SudoPassword}, nil
			}
			slog.Warn("whitelist persist failed", "err", err)
			once.SaveError = err
		}
		return once, nil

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

func (g *Guard) saveRule(tool string, dec ApprovalDecision) error {
	if tool == "web_fetch" && dec.EveryURL {
		return g.whitelist.AddEveryURL()
	}
	return g.whitelist.AddProject(tool, dec.SavedPattern)
}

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
