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

var DefaultRetryBackoff = []time.Duration{250 * time.Millisecond, time.Second, 2 * time.Second}

const DefaultAutoCompactPrompt = `You are summarizing a coding assistant conversation for context compaction.
Produce a concise summary that preserves:
- The user's current goal and any sub-tasks
- Key decisions made and their reasoning
- File paths and code changes discussed or made
- Any pending work or unresolved issues
- Tool results that are still relevant

Be factual and specific. Do not add commentary or analysis.
Write the summary as a narrative, not a bulleted list.`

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
