package tui_test

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func usageEv(in, out int) agent.Event {
	return agent.Event{Kind: agent.EventUsageUpdated, Usage: &common.Usage{InputTokens: in, OutputTokens: out}}
}

func TestStatusBarContent(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetActiveModel("", "opus", 0)
	m.SetYolo(true)
	m = sendEv(m, "main", usageEv(5000, 3000))

	for _, want := range []string{"main", "opus", "%", "YOLO"} {
		requireView(t, m, want)
	}
}

func TestStatusBarNoYolo(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetActiveModel("", "sonnet", 0)
	requireView(t, m, "sonnet")
	requireNoView(t, m, "YOLO")
}

func TestStatusBarModelUnknown(t *testing.T) {
	lines := strings.Split(plainView(sizedModel(120, 24)), "\n")
	status := lines[len(lines)-1]
	if !strings.Contains(status, "main · ? · ") {
		t.Errorf("status line lacks the unknown model marker: %q", status)
	}
}

func TestStatusBarShowsCWD(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetActiveModel("", "opus", 0)
	m.SetHomeDir("/Users/testuser")
	m.SetCWD("/Users/testuser/projects/myapp")
	requireView(t, m, "~/projects/myapp")
}

func TestStatusBarReplacesUsagePerTurn(t *testing.T) {
	m := sizedModel(120, 24)
	m.SetActiveModel("", "opus", 200000)
	m = sendEv(m, "main", usageEv(5000, 3000))
	m = sendEv(m, "main", usageEv(6000, 1000))
	requireView(t, m, "7.0k")
	requireNoView(t, m, "15.0k")
}
