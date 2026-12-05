package main

import (
	"errors"
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/autoclass"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// validateModeFlags rejects flag combinations that auto mode does not support.
// --auto with --prompt is checked by resolveApprove.
func validateModeFlags(auto, yolo bool) error {
	if auto && yolo {
		return errors.New("--auto and --yolo cannot be used together")
	}
	return nil
}

// setupClassifier gives g the auto mode classifier. It does not turn auto
// mode on.
func setupClassifier(g *guard.Guard, settings config.Settings, state *agent.SessionState, cwd string) error {
	fn, err := classifierClient(settings, state)
	if err != nil {
		return err
	}
	g.SetClassifier(autoclass.New(fn, cwd, autoclass.Options{
		MaxRetries: settings.MaxClassifierRetries(),
		MaxTokens:  settings.ClassifierMaxTokens(),
		Timeout:    settings.ClassifierTimeout(),
	}))
	return nil
}

// classifierClient returns the client source for the auto mode classifier.
// Without autoMode.model it follows the active main model in state. With it,
// it builds a client for that model config once.
func classifierClient(settings config.Settings, state *agent.SessionState) (autoclass.ClientFunc, error) {
	if settings.AutoMode == nil || settings.AutoMode.Model == "" {
		return func() (common.Client, string) {
			client, ms := state.ClientAndModel()
			return client, ms.Name
		}, nil
	}
	name := settings.AutoMode.Model
	mc, ok := settings.ModelConfig[name]
	if !ok {
		return nil, fmt.Errorf("model config %q for autoMode.model not found", name)
	}
	key, err := config.ResolveAPIKey(mc)
	if err != nil {
		return nil, fmt.Errorf("autoMode.model %q: %w", name, err)
	}
	client, err := llm.New(mc, key, settings.Retry)
	if err != nil {
		return nil, fmt.Errorf("autoMode.model %q: %w", name, err)
	}
	return func() (common.Client, string) { return client, mc.ModelName }, nil
}
