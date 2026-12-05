package config

import "time"

const (
	DefaultContextWindow     = 128_000
	DefaultMaxTokens         = 16_384
	DefaultThinkingBudget    = 10_240
	MinThinkingBudget        = 1_024
	DefaultShellTimeoutMs    = 120_000
	DefaultMaxShellTimeoutMs = 600_000
	DefaultContextWarnPct    = 0.80
	DefaultContextCritPct    = 0.95
	DefaultRenderThrottleMs  = 16

	DefaultAutoCompactPct      = 0.80
	DefaultAutoCompactLeftover = 32_000

	DefaultWebMaxResults    = 5
	DefaultWebFetchMaxBytes = 50_000
	DefaultWebTimeout       = 30 * time.Second

	// Auto mode classifier request limits.
	DefaultAutoClassifierMaxTokens     = 512
	DefaultAutoClassifierTimeout       = 30 * time.Second
	DefaultAutoClassifierMaxFieldBytes = 4096
)

// Retry defaults for failed LLM requests.
const (
	DefaultRetryMode       = RetryModeExponential
	DefaultRetryMaxRetries = 3
	DefaultRetryBaseMs     = 250
	DefaultRetryMaxDelayMs = 30_000

	// DefaultMaxClassifierRetries is the retry count for auto mode
	// classifier requests.
	DefaultMaxClassifierRetries = 1
)

// EffectiveRenderThrottleMs resolves the renderThrottleMs setting: 0 means
// use DefaultRenderThrottleMs, a negative value disables throttling (0).
func EffectiveRenderThrottleMs(ms int) int {
	switch {
	case ms == 0:
		return DefaultRenderThrottleMs
	case ms < 0:
		return 0
	default:
		return ms
	}
}
