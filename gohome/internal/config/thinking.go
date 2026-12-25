package config

import (
	"fmt"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type ResolvedModel struct {
	Thinking       common.ThinkingMode
	ThinkingBudget int
	MaxTokens      int
}

func ResolveModel(name string, cfg ModelConfig) (ResolvedModel, error) {
	thinking, budget, err := ResolveThinking(name, cfg)
	if err != nil {
		return ResolvedModel{}, err
	}
	if err := ValidateMaxTokensField(name, cfg); err != nil {
		return ResolvedModel{}, err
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
		return "", 0, fmt.Errorf("model config %q: unknown thinking value %q (use \"off\", \"adaptive\" or \"budget\")", name, cfg.Thinking)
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
		return "", 0, fmt.Errorf("model config %q: thinkingBudget %d is below the minimum of %d", name, budget, MinThinkingBudget)
	}
	if budget >= maxTokens {
		return "", 0, fmt.Errorf("model config %q: thinkingBudget %d must be below maxTokens %d", name, budget, maxTokens)
	}
	return mode, budget, nil
}
