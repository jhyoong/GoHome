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

type visionNotices struct {
	ctx       context.Context
	sessionID func() string
	emit      func(sessionID string, ev agent.Event)
	detect    func(ctx context.Context, mc config.ModelConfig, apiKey string) bool

	mu     sync.Mutex
	cancel context.CancelFunc
	warned map[string]bool
}

func newVisionNotices(ctx context.Context, state *agent.SessionState, emit func(string, agent.Event)) *visionNotices {
	hc := &http.Client{}
	return &visionNotices{
		ctx:       ctx,
		sessionID: func() string { return state.Session().ID },
		emit:      emit,
		warned:    map[string]bool{},
		detect: func(ctx context.Context, mc config.ModelConfig, apiKey string) bool {
			return vision.Detect(ctx, hc, mc, apiKey)
		},
	}
}

func (v *visionNotices) check(cfgName string, mc config.ModelConfig) {
	apiKey, err := config.ResolveAPIKey(mc)
	if err != nil {
		slog.Debug("vision check skipped", "err", err)
		return
	}
	v.mu.Lock()
	if v.cancel != nil {
		v.cancel()
	}
	if v.warned[cfgName] {
		v.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	v.cancel = cancel
	v.mu.Unlock()

	go func() {
		defer cancel()
		if v.detect(ctx, mc, apiKey) {
			return
		}
		v.mu.Lock()
		current := ctx.Err() == nil
		if current {
			v.warned[cfgName] = true
		}
		v.mu.Unlock()
		if !current {
			return
		}
		v.emit(v.sessionID(), agent.Event{
			Kind:   agent.EventNotice,
			Notice: fmt.Sprintf("Vision support not detected for %s. Images may be ignored or rejected.", mc.ModelName),
		})
	}()
}
