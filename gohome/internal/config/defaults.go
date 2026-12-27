package config

import (
	"cmp"
	"time"
)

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

func orDefault[T int | float64](v, def T) T {
	if v <= 0 {
		return def
	}
	return v
}

func (s Settings) WithDefaults() Settings {
	s.ShellTimeoutMs = orDefault(s.ShellTimeoutMs, DefaultShellTimeoutMs)
	s.MaxShellTimeoutMs = orDefault(s.MaxShellTimeoutMs, DefaultMaxShellTimeoutMs)
	s.ContextWarnPct = orDefault(s.ContextWarnPct, DefaultContextWarnPct)
	s.ContextCritPct = orDefault(s.ContextCritPct, DefaultContextCritPct)
	s.RenderThrottleMs = cmp.Or(s.RenderThrottleMs, DefaultRenderThrottleMs)
	s.AutoCompactMode = cmp.Or(s.AutoCompactMode, CompactModePercentage)
	s.AutoCompactPct = orDefault(s.AutoCompactPct, DefaultAutoCompactPct)
	s.AutoCompactLeftover = orDefault(s.AutoCompactLeftover, DefaultAutoCompactLeftover)

	if s.WebSearch != nil {
		ws := *s.WebSearch
		ws.MaxResults = cmp.Or(ws.MaxResults, DefaultWebMaxResults)
		ws.FetchMaxBytes = cmp.Or(ws.FetchMaxBytes, DefaultWebFetchMaxBytes)
		s.WebSearch = &ws
	}
	return s
}
