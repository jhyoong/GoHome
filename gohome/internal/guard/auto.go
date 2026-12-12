package guard

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

// Verdict is a classifier's judgement of one tool call.
type Verdict struct {
	Safe   bool
	Reason string
}

// Classifier judges whether a tool call is safe to run without asking the
// user. It is used only in auto mode.
type Classifier interface {
	Classify(ctx context.Context, tool string, input json.RawMessage) (Verdict, error)
}

// classifierBox wraps a Classifier so it can be stored in an atomic.Pointer.
type classifierBox struct{ c Classifier }

// autoSkipTools are allowed in auto mode without a classifier call: they
// cannot destroy anything, or (subagent) their own tool calls are checked.
// web_search and web_fetch are not skipped: a query or URL can carry data out
// of the machine.
var autoSkipTools = map[string]bool{
	"read":     true,
	"subagent": true,
}

// SetClassifier sets the classifier used in auto mode. Safe for concurrent use.
func (g *Guard) SetClassifier(c Classifier) {
	g.classifier.Store(&classifierBox{c: c})
}

// SetYolo enables or disables yolo mode. When yolo is true, Check() allows
// every tool call without consulting the whitelist or frontend. Enabling it
// disables auto mode. Safe for concurrent use.
func (g *Guard) SetYolo(v bool) {
	// Store yolo first, so a classifier answer between the two stores sees
	// yolo on.
	g.yolo.Store(v)
	if v {
		g.auto.Store(false)
	}
}

// SetAuto enables or disables auto mode. Enabling it disables yolo mode.
// Safe for concurrent use.
func (g *Guard) SetAuto(v bool) {
	if v {
		g.yolo.Store(false)
	}
	g.auto.Store(v)
}

// Auto reports the current auto mode state. Safe for concurrent use.
func (g *Guard) Auto() bool {
	return g.auto.Load()
}

// autoOutcome is the result of the auto mode step.
type autoOutcome struct {
	allow  bool   // classifier (or skip list) allowed the call
	reason string // AutoReason: the classifier flagged the call
	errMsg string // AutoError: the classifier could not judge the call
}

// classify runs the auto mode step for one tool call. It returns ctx.Err()
// when the context was cancelled during the classifier request.
func (g *Guard) classify(ctx context.Context, sessionID, tool string, input json.RawMessage) (autoOutcome, error) {
	if autoSkipTools[tool] {
		return autoOutcome{allow: true}, nil
	}
	var c Classifier
	if b := g.classifier.Load(); b != nil {
		c = b.c
	}
	if c == nil {
		return autoOutcome{errMsg: "no classifier configured"}, nil
	}

	start := time.Now()
	v, err := c.Classify(ctx, tool, input)
	elapsed := time.Since(start).Milliseconds()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return autoOutcome{}, ctxErr
	}
	if err != nil {
		slog.Debug("guard auto", "session", sessionID, "tool", tool,
			"auto_verdict", "error", "auto_reason", err.Error(), "auto_ms", elapsed)
		return autoOutcome{errMsg: err.Error()}, nil
	}
	verdict := "dangerous"
	if v.Safe {
		verdict = "safe"
	}
	slog.Debug("guard auto", "session", sessionID, "tool", tool,
		"auto_verdict", verdict, "auto_reason", v.Reason, "auto_ms", elapsed)
	if v.Safe {
		return autoOutcome{allow: true}, nil
	}
	return autoOutcome{reason: v.Reason}, nil
}
