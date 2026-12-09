package tui_test

import (
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// Usage events on a small context window show the 80% warning, and the 95%
// warning once usage passes it.
func TestContextWarnings(t *testing.T) {
	for _, c := range []struct {
		name   string
		totals [][2]int // input and output tokens of each usage event
		want   string
	}{
		{"80 percent", [][2]int{{600, 250}}, "80%"},
		// The first event passes 80% so both warnings fire cleanly.
		{"95 percent supersedes 80 percent", [][2]int{{600, 250}, {700, 260}}, "near limit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newSized()
			m.SetContextWindow(1000)
			for _, u := range c.totals {
				m = sendEv(m, "main", agent.Event{
					Kind:  agent.EventUsageUpdated,
					Usage: &common.Usage{InputTokens: u[0], OutputTokens: u[1]},
				})
			}
			requireView(t, m, c.want)
		})
	}
}
