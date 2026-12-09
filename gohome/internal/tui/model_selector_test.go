package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func sampleModelConfigs() map[string]config.ModelConfig {
	return map[string]config.ModelConfig{
		"anthropic": {
			Wire:      config.WireAnthropic,
			ModelName: "claude-sonnet-4-20250514",
		},
		"openai": {
			Wire:      config.WireOpenAI,
			ModelName: "gpt-4o",
		},
	}
}

func TestModelSelectorRender(t *testing.T) {
	ms := NewModelSelector(sampleModelConfigs(), "anthropic")
	lines := ms.Render(80)
	if len(lines) < 3 {
		t.Fatalf("expected at least 3 lines (search + 2 items), got %d", len(lines))
	}
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "anthropic") {
		t.Error("should show 'anthropic' endpoint")
	}
}

func TestModelSelectorCurrentFirst(t *testing.T) {
	ms := NewModelSelector(sampleModelConfigs(), "openai")
	lines := ms.Render(80)
	firstItem := StripAnsi(lines[1])
	if !strings.Contains(firstItem, "openai") {
		t.Errorf("current endpoint should be listed first: %q", firstItem)
	}
}

func TestModelSelectorCurrentMarked(t *testing.T) {
	ms := NewModelSelector(sampleModelConfigs(), "anthropic")
	lines := ms.Render(80)
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "(current)") {
		t.Error("current endpoint should be marked with (current)")
	}
}

func TestModelSelectorSelectReturnsConfigName(t *testing.T) {
	var got string
	ms := NewModelSelector(sampleModelConfigs(), "anthropic")
	ms.SetOnSelect(func(configName string) { got = configName })
	ms.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	ms.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got == "" {
		t.Errorf("expected a config name, got %q", got)
	}
}

func TestModelSelectorCancel(t *testing.T) {
	cancelled := false
	ms := NewModelSelector(sampleModelConfigs(), "anthropic")
	ms.SetOnCancel(func() { cancelled = true })
	ms.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !cancelled {
		t.Error("Escape should call onCancel")
	}
}
