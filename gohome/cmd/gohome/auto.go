package main

import (
	"errors"
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/autoclass"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// validateModeFlags rejects flag combinations that auto mode does not support.
func validateModeFlags(auto, yolo bool, prompt string) error {
	if auto && yolo {
		return errors.New("--auto and --yolo cannot be used together")
	}
	if auto && prompt != "" {
		return errors.New("--auto cannot be used with --prompt")
	}
	return nil
}

// classifierClient returns the client source for the auto mode classifier.
// Without autoMode.model it follows the active main model in state. With it,
// it builds a client for that model config once.
func classifierClient(settings config.Settings, state *agent.SessionState) (autoclass.ClientFunc, error) {
	if settings.AutoMode == nil || settings.AutoMode.Model == "" {
		return func() (common.Client, string) {
			return state.Client(), state.ModelSettings().Name
		}, nil
	}
	name := settings.AutoMode.Model
	mc, ok := settings.ModelConfig[name]
	if !ok {
		return nil, fmt.Errorf("model config %q for autoMode.model not found", name)
	}
	key, err := config.ResolveAPIKey(mc)
	if err != nil {
		return nil, fmt.Errorf("no API key for autoMode.model %q", name)
	}
	client, err := llm.New(mc, key, settings.RetryBackoffMs)
	if err != nil {
		return nil, fmt.Errorf("autoMode.model %q: %w", name, err)
	}
	return func() (common.Client, string) { return client, mc.ModelName }, nil
}
