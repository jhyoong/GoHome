package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func sampleAnnotated() config.AnnotatedSettings {
	return config.AnnotatedSettings{
		Settings: config.Settings{
			DefaultModel:   "my-model",
			ShellTimeoutMs: 60000,
			ModelConfig: map[string]config.ModelConfig{
				"my-model": {
					Wire:      config.WireAnthropic,
					BaseURL:   "https://api.anthropic.com",
					ModelName: "claude-sonnet-4-20250514",
				},
			},
		},
		GlobalPath:  "~/.gohome/settings.json",
		ProjectPath: "./.gohome/settings.json",
		Sources: map[string]config.Source{
			"defaultModel":      config.SourceGlobal,
			"shellTimeoutMs":    config.SourceGlobal,
			"maxShellTimeoutMs": config.SourceDefault,
			"contextWarnPct":    config.SourceDefault,
			"contextCritPct":    config.SourceDefault,
			"systemPrompt":      config.SourceDefault,
			"retry":             config.SourceDefault,
			"renderThrottleMs":  config.SourceDefault,
		},
		ModelSources: map[string]config.Source{
			"my-model": config.SourceGlobal,
		},
	}
}

func TestConfigOverlay_Render_ShowsSettings(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	lines := co.Render(80)
	joined := strings.Join(lines, "\n")

	if !strings.Contains(joined, "my-model") {
		t.Error("expected model name in render output")
	}
	if !strings.Contains(joined, "60000") {
		t.Error("expected shellTimeoutMs value in render output")
	}
	if !strings.Contains(joined, "global") {
		t.Error("expected source annotation in render output")
	}
	if !strings.Contains(joined, "exponential, 3 retries, 250ms-30000ms") {
		t.Error("expected default retry summary in render output")
	}
	if !strings.Contains(joined, "maxClassifierRetries 1") {
		t.Error("expected maxClassifierRetries in render output")
	}
}

func TestConfigOverlay_Render_ModelRetryOverride(t *testing.T) {
	ann := sampleAnnotated()
	noLimit := -1
	mc := ann.ModelConfig["my-model"]
	mc.Retry = &config.RetryConfig{Mode: config.RetryModeFixed, MaxRetries: &noLimit, BaseMs: 2000}
	ann.ModelConfig["my-model"] = mc
	joined := strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	if !strings.Contains(joined, "retry: fixed, no limit, 2000ms") {
		t.Errorf("expected the model retry override in render output:\n%s", joined)
	}
}

func TestConfigOverlay_Render_ModelTimeouts(t *testing.T) {
	ann := sampleAnnotated()
	joined := strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	if strings.Contains(joined, "timeouts:") {
		t.Errorf("timeouts line shown for a model with default timeouts:\n%s", joined)
	}
	mc := ann.ModelConfig["my-model"]
	mc.HeaderTimeoutMs = 900000
	ann.ModelConfig["my-model"] = mc
	joined = strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	if !strings.Contains(joined, "timeouts: header 900000ms, idle 300000ms") {
		t.Errorf("expected the model timeouts in render output:\n%s", joined)
	}
}

func TestConfigOverlay_Render_ShowsActionItems(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	lines := co.Render(80)
	joined := strings.Join(lines, "\n")

	if !strings.Contains(joined, "Edit global config") {
		t.Error("expected 'Edit global config' action item")
	}
	if !strings.Contains(joined, "Edit project config") {
		t.Error("expected 'Edit project config' action item")
	}
	if !strings.Contains(joined, "Run setup wizard") {
		t.Error("expected 'Run setup wizard' action item")
	}
}

func TestConfigOverlay_EscCloses(t *testing.T) {
	closed := false
	co := NewConfigOverlay(sampleAnnotated(), func() { closed = true }, nil)
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !closed {
		t.Fatal("expected Esc to trigger close callback")
	}
}

func TestConfigOverlay_ArrowNavigation(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	if co.actions.selected != 0 {
		t.Fatalf("initial selection: got %d, want 0", co.actions.selected)
	}
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	if co.actions.selected != 1 {
		t.Errorf("after down: got %d, want 1", co.actions.selected)
	}
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})
	if co.actions.selected != 0 {
		t.Errorf("after up: got %d, want 0", co.actions.selected)
	}
}

func TestConfigOverlay_EnterSelectsAction(t *testing.T) {
	var selectedAction string
	onEdit := func(scope string) tea.Cmd {
		selectedAction = scope
		return nil
	}
	co := NewConfigOverlay(sampleAnnotated(), func() {}, onEdit)
	// First item is "Edit global config"
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if selectedAction != "global" {
		t.Errorf("expected global action, got %q", selectedAction)
	}
}

func TestSlashConfig_OpensOverlay(t *testing.T) {
	m := New(nil, "")
	m.SetSettings(config.Settings{
		ModelConfig: map[string]config.ModelConfig{
			"test": {Wire: config.WireAnthropic, ModelName: "m"},
		},
		DefaultModel: "test",
	})
	m.SetSlashCallbacks(SlashCallbacks{
		OpenConfig: func() (config.AnnotatedSettings, error) {
			return sampleAnnotated(), nil
		},
	})
	m.handleSlashCommand("/config")
	if m.activeModal == nil {
		t.Fatal("expected config overlay to be open after /config")
	}
}

func TestConfigOverlay_WizardAction(t *testing.T) {
	var editScope string
	co := NewConfigOverlay(sampleAnnotated(), func() {}, func(scope string) tea.Cmd {
		editScope = scope
		return nil
	})
	// Navigate to "Run setup wizard" (third item)
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if editScope != "wizard" {
		t.Errorf("expected wizard scope, got %q", editScope)
	}
}

func TestConfigOverlay_Render_EmptyConfig(t *testing.T) {
	empty := config.AnnotatedSettings{
		Settings: config.Settings{
			ModelConfig: map[string]config.ModelConfig{},
		},
		Sources:      map[string]config.Source{},
		ModelSources: map[string]config.Source{},
	}
	co := NewConfigOverlay(empty, func() {}, nil)
	lines := co.Render(80)
	if len(lines) == 0 {
		t.Fatal("expected non-empty render even with empty config")
	}
}

func renderedLines(co *ConfigOverlay) []string {
	return strings.Split(strings.Join(co.Render(80), "\n"), "\n")
}

func TestConfigOverlay_ClipsToMaxH(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	full := renderedLines(co)
	co.SetMaxH(8)
	got := renderedLines(co)
	if len(got) > 8 {
		t.Fatalf("got %d lines, want at most 8", len(got))
	}
	if len(full) <= 8 {
		t.Fatalf("sample config too short to test clipping: %d lines", len(full))
	}
	if !strings.Contains(got[0], "Configuration") {
		t.Errorf("expected view to start at the top, got %q", got[0])
	}
}

func TestConfigOverlay_NoClipWhenMaxHUnset(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	before := strings.Join(co.Render(80), "\n")
	co.SetMaxH(1000)
	after := strings.Join(co.Render(80), "\n")
	if before != after {
		t.Errorf("render changed when content fits:\n%s\n---\n%s", before, after)
	}
}

func TestConfigOverlay_PgDownPgUpScroll(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	co.SetMaxH(6)
	top := renderedLines(co)[0]
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyPgDown})
	scrolled := renderedLines(co)[0]
	if scrolled == top {
		t.Fatalf("expected PgDown to scroll, first line still %q", scrolled)
	}
	for range 10 {
		co.HandleInput(tea.KeyPressMsg{Code: tea.KeyPgUp})
	}
	if got := renderedLines(co)[0]; got != top {
		t.Errorf("after PgUp: got first line %q, want %q", got, top)
	}
}

func TestConfigOverlay_SelectionStaysVisible(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	co.SetMaxH(6)
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	joined := StripAnsi(strings.Join(renderedLines(co), "\n"))
	if !strings.Contains(joined, "›  Run setup wizard") {
		t.Errorf("expected selected action visible after Down, got:\n%s", joined)
	}
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})
	joined = StripAnsi(strings.Join(renderedLines(co), "\n"))
	if !strings.Contains(joined, "›  Edit project config") {
		t.Errorf("expected selected action visible after Up, got:\n%s", joined)
	}
}

// Typing in the filter moves the selection, so the selected action must come
// back into view even after the user scrolled away with PgDn.
func TestConfigOverlay_FilterTypingKeepsSelectionVisible(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	co.SetMaxH(6)
	renderedLines(co)
	co.HandleInput(tea.KeyPressMsg{Code: tea.KeyPgDown})
	renderedLines(co)
	co.HandleInput(tea.KeyPressMsg{Code: 'w', Text: "w"})
	joined := StripAnsi(strings.Join(renderedLines(co), "\n"))
	if !strings.Contains(joined, "›  Run setup wizard") {
		t.Errorf("expected the selected action visible after typing, got:\n%s", joined)
	}
}

func TestSlashConfig_SetsMaxHOnOpenAndResize(t *testing.T) {
	m := sizedModel(80, 20)
	m.openConfigOverlayWith(sampleAnnotated())
	co, ok := m.activeModal.(*ConfigOverlay)
	if !ok {
		t.Fatal("expected config overlay to be open")
	}
	if co.maxH != m.approvalMaxHeight() || co.maxH <= 0 {
		t.Errorf("on open: maxH = %d, want %d", co.maxH, m.approvalMaxHeight())
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	if co.maxH != m.approvalMaxHeight() {
		t.Errorf("after resize: maxH = %d, want %d", co.maxH, m.approvalMaxHeight())
	}
}

func TestConfigOverlay_Render_ClassifierLimits(t *testing.T) {
	ann := sampleAnnotated()
	joined := strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	for _, want := range []string{"autoMode.maxTokens   512", "autoMode.timeoutMs   30000"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected %q in render output:\n%s", want, joined)
		}
	}
	ann.AutoMode = &config.AutoModeConfig{MaxTokens: 4096, TimeoutMs: 120000}
	joined = strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	for _, want := range []string{"autoMode.maxTokens   4096", "autoMode.timeoutMs   120000"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected %q in render output:\n%s", want, joined)
		}
	}
}

func TestConfigOverlay_Render_KeyAndThinkingFlag(t *testing.T) {
	ann := sampleAnnotated()
	joined := strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	if !strings.Contains(joined, "apiKey: none (no auth header)") {
		t.Errorf("expected the no-key line:\n%s", joined)
	}
	if strings.Contains(joined, "chatTemplateEnableThinking") {
		t.Errorf("thinking flag shown when not set:\n%s", joined)
	}
	mc := ann.ModelConfig["my-model"]
	mc.Wire = config.WireOpenAI
	mc.APIKeyEnv = "KEY"
	mc.ChatTemplateEnableThinking = true
	ann.ModelConfig["my-model"] = mc
	joined = strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	if strings.Contains(joined, "apiKey: none") {
		t.Errorf("no-key line shown for a model with apiKeyEnv:\n%s", joined)
	}
	if !strings.Contains(joined, "chatTemplateEnableThinking: on") {
		t.Errorf("expected the thinking flag line:\n%s", joined)
	}
}

func TestConfigOverlay_Render_SystemPromptSections(t *testing.T) {
	ann := sampleAnnotated()
	if joined := strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n"); !strings.Contains(joined, "systemPrompt         (defaults)") {
		t.Errorf("expected (defaults) for an unset systemPrompt:\n%s", joined)
	}
	empty, extra, off := "", "x", false
	ann.SystemPrompt = &config.SystemPromptConfig{Style: &empty, Environment: &off, Append: &extra}
	joined := strings.Join(NewConfigOverlay(ann, func() {}, nil).Render(80), "\n")
	if !strings.Contains(joined, "systemPrompt         style (removed), environment (removed), append") {
		t.Errorf("expected the changed sections listed:\n%s", joined)
	}
}

func TestConfigOverlay_HandlePasteFiltersList(t *testing.T) {
	co := NewConfigOverlay(sampleAnnotated(), func() {}, nil)
	co.HandlePaste("wizard")

	if got := len(co.actions.filtered); got != 1 {
		t.Fatalf("filtered = %d items, want 1", got)
	}
	if co.actions.filtered[0].Value != "wizard" {
		t.Errorf("filtered item = %q, want wizard", co.actions.filtered[0].Value)
	}
}

// Picking an action in /config closes the overlay, then opens the editor
// (returns a command) or the setup wizard.
func TestSlashConfig_ActionsOpenEditorOrWizard(t *testing.T) {
	t.Setenv("EDITOR", "true")
	dir := t.TempDir()
	ann := sampleAnnotated()
	ann.GlobalPath = filepath.Join(dir, "global.json")
	ann.ProjectPath = filepath.Join(dir, "project.json")
	for _, c := range []struct {
		name   string
		downs  int
		wizard bool
		file   string
	}{
		{"global", 0, false, ann.GlobalPath},
		{"project", 1, false, ann.ProjectPath},
		{"wizard", 2, true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := sizedModel(80, 24)
			m.openConfigOverlayWith(ann)
			for range c.downs {
				pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
			}
			_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			if c.wizard {
				if _, ok := m.activeModal.(*ConfigWizard); !ok {
					t.Fatalf("activeModal = %T, want *ConfigWizard", m.activeModal)
				}
				return
			}
			if m.activeModal != nil {
				t.Errorf("activeModal = %T, want nil", m.activeModal)
			}
			if cmd == nil {
				t.Fatal("expected a command that opens the editor")
			}
			if _, err := os.Stat(c.file); err != nil {
				t.Errorf("config file was not created: %v", err)
			}
		})
	}
}
