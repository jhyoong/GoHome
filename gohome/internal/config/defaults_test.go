package config

import (
	"reflect"
	"testing"
)

func TestWithDefaults_Unset(t *testing.T) {
	got := Settings{WebSearch: &WebSearchConfig{Backend: "searxng"}}.WithDefaults()
	want := Settings{
		ShellTimeoutMs:      DefaultShellTimeoutMs,
		MaxShellTimeoutMs:   DefaultMaxShellTimeoutMs,
		ContextWarnPct:      DefaultContextWarnPct,
		ContextCritPct:      DefaultContextCritPct,
		RenderThrottleMs:    DefaultRenderThrottleMs,
		AutoCompactMode:     CompactModePercentage,
		AutoCompactPct:      DefaultAutoCompactPct,
		AutoCompactLeftover: DefaultAutoCompactLeftover,
		WebSearch: &WebSearchConfig{
			Backend:       "searxng",
			MaxResults:    DefaultWebMaxResults,
			FetchMaxBytes: DefaultWebFetchMaxBytes,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestWithDefaults_KeepsSetValues(t *testing.T) {
	in := Settings{
		ShellTimeoutMs:      1000,
		MaxShellTimeoutMs:   2000,
		ContextWarnPct:      0.5,
		ContextCritPct:      0.9,
		RenderThrottleMs:    50,
		AutoCompact:         true,
		AutoCompactMode:     CompactModeLeftover,
		AutoCompactPct:      0.5,
		AutoCompactLeftover: 1000,
		AutoCompactPrompt:   "p",
		WebSearch:           &WebSearchConfig{MaxResults: 7, FetchMaxBytes: 100},
	}
	got := in.WithDefaults()
	if !reflect.DeepEqual(got, in) {
		t.Errorf("got %+v\nwant %+v", got, in)
	}
}

func TestWithDefaults_DoesNotChangeCaller(t *testing.T) {
	ws := &WebSearchConfig{}
	_ = Settings{WebSearch: ws}.WithDefaults()
	if ws.MaxResults != 0 || ws.FetchMaxBytes != 0 {
		t.Errorf("caller's webSearch changed: %+v", ws)
	}
}

func TestWithDefaults_RenderThrottle(t *testing.T) {
	for _, c := range []struct{ in, want int }{
		{0, DefaultRenderThrottleMs},
		{-1, -1}, // off
		{50, 50},
	} {
		if got := (Settings{RenderThrottleMs: c.in}).WithDefaults().RenderThrottleMs; got != c.want {
			t.Errorf("renderThrottleMs %d: got %d, want %d", c.in, got, c.want)
		}
	}
}

func TestWithDefaults_ContextThresholds(t *testing.T) {
	cases := []struct {
		warn, crit         float64
		wantWarn, wantCrit float64
	}{
		{0, 0, DefaultContextWarnPct, DefaultContextCritPct},
		{0.5, 0, 0.5, DefaultContextCritPct},
		{0, 0.9, DefaultContextWarnPct, 0.9},
		{0.9, 0.5, DefaultContextWarnPct, DefaultContextCritPct},   // warn >= crit
		{0.97, 0, DefaultContextWarnPct, DefaultContextCritPct},    // warn >= default crit
		{0.5, 1.5, DefaultContextWarnPct, DefaultContextCritPct},   // crit above 1
		{-0.1, -0.2, DefaultContextWarnPct, DefaultContextCritPct}, // negative
	}
	for _, c := range cases {
		got := Settings{ContextWarnPct: c.warn, ContextCritPct: c.crit}.WithDefaults()
		if got.ContextWarnPct != c.wantWarn || got.ContextCritPct != c.wantCrit {
			t.Errorf("warn %v crit %v: got %v %v, want %v %v",
				c.warn, c.crit, got.ContextWarnPct, got.ContextCritPct, c.wantWarn, c.wantCrit)
		}
	}
}
