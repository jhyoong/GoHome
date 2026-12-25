// Package llm builds clients per wire format.
package llm

import (
	"fmt"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/anthropic"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/openai"
)

func RetryPolicy(global *config.RetryConfig, e config.ModelConfig) common.RetryPolicy {
	r := config.EffectiveRetry(global, e.Retry)
	return common.RetryPolicy{
		Mode:       r.Mode,
		MaxRetries: *r.MaxRetries,
		Base:       time.Duration(r.BaseMs) * time.Millisecond,
		MaxDelay:   time.Duration(r.MaxDelayMs) * time.Millisecond,
	}
}

func New(e config.ModelConfig, apiKey string, global *config.RetryConfig) (common.Client, error) {
	policy := RetryPolicy(global, e)
	switch e.Wire {
	case config.WireAnthropic:
		return anthropic.New(e, apiKey, policy), nil
	case config.WireOpenAI:
		return openai.New(e, apiKey, policy), nil
	default:
		return nil, fmt.Errorf("unknown wire: %q", e.Wire)
	}
}
