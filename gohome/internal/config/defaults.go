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

	DefaultAutoClassifierMaxTokens     = 512
	DefaultAutoClassifierTimeout       = 30 * time.Second
	DefaultAutoClassifierMaxFieldBytes = 4096
)

const (
	DefaultRetryMode       = RetryModeExponential
	DefaultRetryMaxRetries = 3
	DefaultRetryBaseMs     = 250
	DefaultRetryMaxDelayMs = 30_000

	DefaultMaxClassifierRetries = 1
)

func (s Settings) WithDefaults() Settings {
	if s.ShellTimeoutMs <= 0 {
		s.ShellTimeoutMs = DefaultShellTimeoutMs
	}
	if s.MaxShellTimeoutMs <= 0 {
		s.MaxShellTimeoutMs = DefaultMaxShellTimeoutMs
	}

	if s.ContextWarnPct <= 0 {
		s.ContextWarnPct = DefaultContextWarnPct
	}
	if s.ContextCritPct <= 0 {
		s.ContextCritPct = DefaultContextCritPct
	}
	if s.ContextWarnPct >= s.ContextCritPct || s.ContextWarnPct > 1 || s.ContextCritPct > 1 {
		s.ContextWarnPct = DefaultContextWarnPct
		s.ContextCritPct = DefaultContextCritPct
	}

	if s.RenderThrottleMs == 0 {
		s.RenderThrottleMs = DefaultRenderThrottleMs
	}

	if s.AutoCompactMode == "" {
		s.AutoCompactMode = CompactModePercentage
	}
	if s.AutoCompactPct <= 0 {
		s.AutoCompactPct = DefaultAutoCompactPct
	}
	if s.AutoCompactLeftover <= 0 {
		s.AutoCompactLeftover = DefaultAutoCompactLeftover
	}

	if s.WebSearch != nil {
		ws := *s.WebSearch
		if ws.MaxResults == 0 {
			ws.MaxResults = DefaultWebMaxResults
		}
		if ws.FetchMaxBytes == 0 {
			ws.FetchMaxBytes = DefaultWebFetchMaxBytes
		}
		s.WebSearch = &ws
	}
	return s
}
