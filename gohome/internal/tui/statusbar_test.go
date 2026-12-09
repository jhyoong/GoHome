package tui_test

import (
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

// usageEv is a usage update with the given token counts.
func usageEv(in, out int) agent.Event {
	return agent.Event{Kind: agent.EventUsageUpdated, Usage: &common.Usage{InputTokens: in, OutputTokens: out}}
}

// The status bar shows the session, model, a percentage and the yolo flag.
func TestStatusBarContent(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetModelName("opus")
	m.SetYolo(true)
	m = sendEv(m, "main", usageEv(5000, 3000))

	for _, want := range []string{"main", "opus", "%", "YOLO"} {
		requireView(t, m, want)
	}
}

func TestStatusBarNoYolo(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetModelName("sonnet")
	requireView(t, m, "sonnet")
	requireNoView(t, m, "YOLO")
}

// "?" is shown when no model name is set.
func TestStatusBarModelUnknown(t *testing.T) {
	requireView(t, sizedModel(120, 24), "?")
}

func TestStatusBarShowsCWD(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetModelName("opus")
	m.SetHomeDir("/Users/testuser")
	m.SetCWD("/Users/testuser/projects/myapp")
	requireView(t, m, "~/projects/myapp")
}

// Each usage event replaces the previous one rather than accumulating, since
// the LLM reports total context usage per turn (input_tokens already includes
// the full conversation history).
func TestStatusBarReplacesUsagePerTurn(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetModelName("opus")
	m.SetContextWindow(200000)
	m = sendEv(m, "main", usageEv(5000, 3000))
	// Input grew to 6000 (includes prior history), output 1000: the bar shows
	// 7000 = "7.0k", not the accumulated 15000.
	m = sendEv(m, "main", usageEv(6000, 1000))
	requireView(t, m, "7.0k")
	requireNoView(t, m, "15.0k")
}
