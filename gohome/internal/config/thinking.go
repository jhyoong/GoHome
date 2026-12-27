package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type ResolvedModel struct {
	Thinking       common.ThinkingMode
	ThinkingBudget int
	MaxTokens      int
}

var errRequired = errors.New("is required")

func (c ModelConfig) Missing() []string {
	var out []string
	for _, f := range []struct {
		key     string
		missing bool
	}{
		{"wire", c.Wire == ""},
		{"baseURL", c.BaseURL == ""},
		{"modelName", strings.TrimSpace(c.ModelName) == ""},
		{"contextWindow", c.ContextWindow <= 0},
	} {
		if f.missing {
			out = append(out, f.key)
		}
	}
	return out
}

func ResolveModel(name string, cfg ModelConfig) (ResolvedModel, error) {
	thinking, budget, err := ResolveThinking(name, cfg)
	if err != nil {
		return ResolvedModel{}, err
	}
	if err := ValidateMaxTokensField(name, cfg); err != nil {
		return ResolvedModel{}, err
	}
	if cfg.Wire != "" && cfg.Wire != WireAnthropic && cfg.Wire != WireOpenAI {
		return ResolvedModel{}, atKey(fmt.Errorf("model config %q: unknown wire %q (use %q or %q)", name, cfg.Wire, WireAnthropic, WireOpenAI),
			"modelConfig", name, "wire")
	}
	if missing := cfg.Missing(); len(missing) > 0 {
		return ResolvedModel{}, atKey(fmt.Errorf("model config %q: %s %w", name, missing[0], errRequired), "modelConfig", name, missing[0])
	}
	return ResolvedModel{Thinking: thinking, ThinkingBudget: budget, MaxTokens: maxTokensOf(cfg)}, nil
}

func maxTokensOf(cfg ModelConfig) int {
	if cfg.MaxTokens <= 0 {
		return DefaultMaxTokens
	}
	return cfg.MaxTokens
}

func ResolveThinking(name string, cfg ModelConfig) (common.ThinkingMode, int, error) {
	mode := common.ThinkingMode(cfg.Thinking)
	switch mode {
	case "":
		if cfg.ThinkingBudget > 0 {
			mode = common.ThinkingModeBudget
		} else {
			mode = common.ThinkingModeAdaptive
		}
	case common.ThinkingModeOff, common.ThinkingModeAdaptive, common.ThinkingModeBudget:
	default:
		return "", 0, atKey(fmt.Errorf("model config %q: unknown thinking value %q (use \"off\", \"adaptive\" or \"budget\")", name, cfg.Thinking),
			"modelConfig", name, "thinking")
	}
	if mode != common.ThinkingModeBudget {
		return mode, 0, nil
	}
	if cfg.Wire != WireAnthropic {
		return mode, cfg.ThinkingBudget, nil
	}

	budget := cfg.ThinkingBudget
	if budget <= 0 {
		budget = DefaultThinkingBudget
	}
	maxTokens := maxTokensOf(cfg)
	if budget < MinThinkingBudget {
		return "", 0, atKey(fmt.Errorf("model config %q: thinkingBudget %d is below the minimum of %d", name, budget, MinThinkingBudget),
			"modelConfig", name, "thinkingBudget")
	}
	if budget >= maxTokens {
		err := atKey(fmt.Errorf("model config %q: thinkingBudget %d must be below maxTokens %d", name, budget, maxTokens),
			"modelConfig", name, "thinkingBudget")
		return "", 0, atKey(err, "modelConfig", name, "maxTokens")
	}
	return mode, budget, nil
}
