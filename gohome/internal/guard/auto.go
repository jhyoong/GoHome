package guard

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

type Verdict struct {
	Safe   bool
	Reason string
}

type Classifier interface {
	Classify(ctx context.Context, tool string, input json.RawMessage) (Verdict, error)
}

var autoSkipTools = map[string]bool{
	"read":     true,
	"subagent": true,
}

func (g *Guard) SetClassifier(c Classifier) {
	g.classifier.Store(&c)
}

func (g *Guard) SetYolo(v bool) {
	g.yolo.Store(v)
	if v {
		g.auto.Store(false)
	}
}

func (g *Guard) SetAuto(v bool) {
	if v {
		g.yolo.Store(false)
	}
	g.auto.Store(v)
}

func (g *Guard) Yolo() bool {
	return g.yolo.Load()
}

func (g *Guard) Auto() bool {
	return g.auto.Load()
}

type autoOutcome struct {
	allow  bool
	reason string
	errMsg string
}

func (g *Guard) classify(ctx context.Context, sessionID, tool string, input json.RawMessage) (autoOutcome, error) {
	if autoSkipTools[tool] {
		return autoOutcome{allow: true}, nil
	}
	var c Classifier
	if p := g.classifier.Load(); p != nil {
		c = *p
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
