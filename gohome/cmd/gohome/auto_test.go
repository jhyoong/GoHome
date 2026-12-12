package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/llmtest"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func TestClassifierClientDefaultUsesState(t *testing.T) {
	a := &llmtest.Client{}
	state := agent.NewSessionState(session.NewSession("s", "/r", "m1", "c1"), nil, a)
	state.SetModelSettings(agent.ModelSettings{Name: "m1", ConfigName: "c1"})

	fn, err := classifierClient(config.Settings{}, state)
	if err != nil {
		t.Fatal(err)
	}
	if c, model, cfg := fn(); c != a || model != "m1" || cfg != "c1" {
		t.Errorf("got %v %q %q", c, model, cfg)
	}

	b := &llmtest.Client{}
	state.SetClientAndModel(b, agent.ModelSettings{Name: "m2", ConfigName: "c2"})
	if c, model, cfg := fn(); c != b || model != "m2" || cfg != "c2" {
		t.Errorf("after switch: got %v %q %q", c, model, cfg)
	}
}

func TestClassifierClientOverrides(t *testing.T) {
	fast := func(mc config.ModelConfig) config.Settings {
		mc.Wire, mc.BaseURL, mc.ModelName = config.WireOpenAI, "http://127.0.0.1:1", "small"
		return config.Settings{
			ModelConfig: map[string]config.ModelConfig{"fast": mc},
			AutoMode:    &config.AutoModeConfig{Model: "fast"},
		}
	}
	cases := []struct {
		name    string
		s       config.Settings
		wantErr string
		errIs   error
	}{
		{name: "unknown model", s: config.Settings{AutoMode: &config.AutoModeConfig{Model: "nope"}}, wantErr: "nope"},
		{name: "no key is allowed", s: fast(config.ModelConfig{})},
		{name: "unset key env", s: fast(config.ModelConfig{APIKeyEnv: "GOHOME_TEST_UNSET_KEY_7A1"}),
			wantErr: "GOHOME_TEST_UNSET_KEY_7A1", errIs: config.ErrAPIKeyEnvNotSet},
		{name: "with key", s: fast(config.ModelConfig{APIKey: "k"})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			main := &llmtest.Client{}
			fn, err := classifierClient(c.s, agent.NewSessionState(nil, nil, main))
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want error containing %q", err, c.wantErr)
				}
				if c.errIs != nil && !errors.Is(err, c.errIs) {
					t.Errorf("err = %v, want %v", err, c.errIs)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// The override builds its own client, not the main one.
			if cl, model, cfg := fn(); cl == nil || cl == common.Client(main) || model != "small" || cfg != "fast" {
				t.Errorf("got %v %q %q", cl, model, cfg)
			}
		})
	}
}
