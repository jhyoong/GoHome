package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/vision"
)

// visionNotices runs the background vision check and shows one warning
// notice per model config when no check finds vision support.
type visionNotices struct {
	ctx       context.Context // cancelled on shutdown
	sessionID func() string   // the current session, read when the result arrives
	emit      func(sessionID string, ev agent.Event)
	detect    func(ctx context.Context, mc config.ModelConfig, apiKey string) bool

	mu     sync.Mutex
	gen    int
	warned map[string]bool
}

func newVisionNotices(ctx context.Context, state *agent.SessionState, emit func(string, agent.Event)) *visionNotices {
	hc := &http.Client{}
	return &visionNotices{
		ctx:       ctx,
		sessionID: func() string { return state.Session().ID },
		emit:      emit,
		detect: func(ctx context.Context, mc config.ModelConfig, apiKey string) bool {
			return vision.Detect(ctx, hc, mc, apiKey)
		},
	}
}

// check starts a background check for the model config cfgName. It never
// blocks. A result is dropped when another check started after this one.
func (v *visionNotices) check(cfgName string, mc config.ModelConfig) {
	apiKey, err := config.ResolveAPIKey(mc)
	if err != nil {
		slog.Debug("vision check skipped", "err", err)
		return
	}
	v.mu.Lock()
	v.gen++
	gen := v.gen
	v.mu.Unlock()

	go func() {
		if v.detect(v.ctx, mc, apiKey) || v.ctx.Err() != nil {
			return
		}
		v.mu.Lock()
		stale := gen != v.gen || v.warned[cfgName]
		if !stale {
			if v.warned == nil {
				v.warned = map[string]bool{}
			}
			v.warned[cfgName] = true
		}
		v.mu.Unlock()
		if stale {
			return
		}
		v.emit(v.sessionID(), agent.Event{
			Kind:   agent.EventNotice,
			Notice: fmt.Sprintf("Vision support not detected for %s. Images may be ignored or rejected.", mc.ModelName),
		})
	}()
}
