package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// namedClient is a distinct common.Client value for identity checks. It is
// never asked to stream.
type namedClient struct{ name string }

func (c *namedClient) Stream(context.Context, common.Request) (<-chan common.StreamEvent, error) {
	return nil, nil
}

func TestValidateModeFlags(t *testing.T) {
	cases := []struct {
		auto, yolo bool
		wantErr    string
	}{
		{true, true, "--yolo"},
		{true, false, ""},
		{false, true, ""},
	}
	for _, c := range cases {
		err := validateModeFlags(c.auto, c.yolo)
		if c.wantErr == "" {
			if err != nil {
				t.Errorf("%+v: unexpected error %v", c, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%+v: got %v, want error containing %q", c, err, c.wantErr)
		}
	}
}

func TestClassifierClientDefaultUsesState(t *testing.T) {
	a := &namedClient{"a"}
	state := agent.NewSessionState(session.NewSession("s", "/r", "m1", "c1"), nil, a)
	state.SetModelSettings(agent.ModelSettings{Name: "m1"})

	fn, err := classifierClient(config.Settings{}, state)
	if err != nil {
		t.Fatal(err)
	}
	if c, name := fn(); c != a || name != "m1" {
		t.Errorf("got %v %q", c, name)
	}

	b := &namedClient{"b"}
	state.SetClient(b)
	state.SetModelSettings(agent.ModelSettings{Name: "m2"})
	if c, name := fn(); c != b || name != "m2" {
		t.Errorf("after switch: got %v %q", c, name)
	}
}

func TestClassifierClientUnknownModel(t *testing.T) {
	s := config.Settings{AutoMode: &config.AutoModeConfig{Model: "nope"}}
	_, err := classifierClient(s, agent.NewSessionState(nil, nil, nil))
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("got %v", err)
	}
}

func TestClassifierClientOverrideNoKey(t *testing.T) {
	s := config.Settings{
		ModelConfig: map[string]config.ModelConfig{"fast": {Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", ModelName: "small"}},
		AutoMode:    &config.AutoModeConfig{Model: "fast"},
	}
	fn, err := classifierClient(s, agent.NewSessionState(nil, nil, nil))
	if err != nil {
		t.Fatalf("no key should be allowed: %v", err)
	}
	if c, name := fn(); c == nil || name != "small" {
		t.Errorf("got %v %q", c, name)
	}
}

func TestClassifierClientOverrideUnsetKeyEnv(t *testing.T) {
	s := config.Settings{
		ModelConfig: map[string]config.ModelConfig{"fast": {Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", APIKeyEnv: "GOHOME_TEST_UNSET_KEY_7A1", ModelName: "small"}},
		AutoMode:    &config.AutoModeConfig{Model: "fast"},
	}
	_, err := classifierClient(s, agent.NewSessionState(nil, nil, nil))
	if !errors.Is(err, config.ErrAPIKeyEnvNotSet) || !strings.Contains(err.Error(), "GOHOME_TEST_UNSET_KEY_7A1") {
		t.Errorf("got %v", err)
	}
}

func TestClassifierClientOverride(t *testing.T) {
	s := config.Settings{
		ModelConfig: map[string]config.ModelConfig{"fast": {Wire: config.WireOpenAI, BaseURL: "http://127.0.0.1:1", APIKey: "k", ModelName: "small"}},
		AutoMode:    &config.AutoModeConfig{Model: "fast"},
	}
	main := &namedClient{"main"}
	fn, err := classifierClient(s, agent.NewSessionState(nil, nil, main))
	if err != nil {
		t.Fatal(err)
	}
	c, name := fn()
	if c == nil || c == common.Client(main) || name != "small" {
		t.Errorf("got %v %q", c, name)
	}
}
