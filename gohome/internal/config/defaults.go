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

// WithDefaults returns a copy of s with unset values replaced by their
// defaults. It is for the settings in use at runtime: the settings files,
// --config output and /config show the values as written.
//
//   - shellTimeoutMs and maxShellTimeoutMs: 0 or less means the default.
//   - contextWarnPct and contextCritPct: 0 or less means the default. If the
//     result has warn >= crit, or either is above 1, both get their defaults.
//   - renderThrottleMs: 0 means the default. A negative value turns
//     throttling off and is kept.
//   - autoCompactMode, autoCompactPct and autoCompactLeftover: empty, 0 or
//     less means the default.
//   - webSearch maxResults and fetchMaxBytes: 0 means the default.
//
// The auto mode classifier limits have their own methods
// (ClassifierMaxTokens, ClassifierTimeout, MaxClassifierRetries), and a
// model's maxTokens is resolved when the model is made active.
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
		ws := *s.WebSearch // copy: s shares the pointer with the caller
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
