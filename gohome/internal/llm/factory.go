// Package llm provides a factory that builds the right wire-format adapter
// for a configured model config.
package llm

import (
	"fmt"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/anthropic"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/llm/openai"
)

// RetryPolicy returns the retry policy for model config e: its own retry
// block laid over the global one, with defaults for unset fields.
func RetryPolicy(global *config.RetryConfig, e config.ModelConfig) common.RetryPolicy {
	r := config.EffectiveRetry(global, e.Retry)
	return common.RetryPolicy{
		Mode:       r.Mode,
		MaxRetries: *r.MaxRetries,
		Base:       time.Duration(r.BaseMs) * time.Millisecond,
		MaxDelay:   time.Duration(r.MaxDelayMs) * time.Millisecond,
	}
}

// New returns a common.Client for the model config's wire format. global is
// the global retry block (nil means the defaults); e.Retry overrides it.
// It returns an error for an unknown wire.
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
