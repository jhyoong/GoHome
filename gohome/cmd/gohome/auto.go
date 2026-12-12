package main

import (
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/autoclass"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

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
		return func() (common.Client, string, string) {
			client, ms := state.ClientAndModel()
			return client, ms.Name, ms.ConfigName
		}, nil
	}
	client, mc, err := newClient(settings, settings.AutoMode.Model)
	if err != nil {
		return nil, fmt.Errorf("autoMode.model: %w", err)
	}
	name := settings.AutoMode.Model
	return func() (common.Client, string, string) { return client, mc.ModelName, name }, nil
}
