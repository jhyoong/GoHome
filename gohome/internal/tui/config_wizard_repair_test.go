package tui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

const brokenFile = `{
  "defaultModel": "local",
  "modelConfig": {
    "local": {"wire": "openai", "baseURL": "http://l", "modelName": "q", "contextWindow": 8000,
      "headers": {"X-Team": "a"}},
    "spare": {"wire": "openai", "baseURL": "http://s", "modelName": "s", "contextWindow": 4000},
    "broken": {"wire": "openai", "baseURL": "http://b", "modelName": "b"}
  },
  "systemPrompt": "old string form",
  "shellTimeoutMs": 5000,
  "theme": {"selection": "teal"}
}`

func repairWizard(t *testing.T, current string) *ConfigWizard {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(out, []byte(current), 0o600); err != nil {
		t.Fatal(err)
	}
	var cur map[string]json.RawMessage
	if strings.HasPrefix(current, "{\n") {
		cur = currentObj(t, current)
	}
	return NewConfigWizard(WizardOptions{
		Path:    out,
		Current: cur,
		Repair:  &WizardRepair{LoadErr: errors.New("systemPrompt must be an object"), BackupPath: out + ".bak-20261206-171205"},
	}, func() {}, func(string) {})
}

func TestRepairBannerShown(t *testing.T) {
	w := repairWizard(t, brokenFile)
	r := StripAnsi(strings.Join(w.Render(400), "\n"))
	if !strings.Contains(r, "Settings could not be loaded: systemPrompt must be an object") ||
		!strings.Contains(r, "Backup saved to "+w.outputPath+".bak-20261206-171205. Valid settings will be kept.") {
		t.Errorf("banner missing:\n%s", r)
	}
}

func TestRepairCarriesOverAndListsDropped(t *testing.T) {
	w := repairWizard(t, brokenFile)
	// Keep every current value: openai path with env... the file has no key, so
	// keySource keeps "No key".
	pressEnter(w, 15) // every step up to and including Save
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %s errMsg = %q", w.step, w.errMsg)
	}
	m := readSaved(t, w)
	if m["shellTimeoutMs"] != float64(5000) {
		t.Errorf("shellTimeoutMs not carried over: %v", m)
	}
	if e := entry(m, "local"); e["headers"] == nil {
		t.Errorf("chosen entry lost its headers: %v", e)
	}
	if _, ok := m["modelConfig"].(map[string]any)["spare"]; !ok {
		t.Error("valid spare entry not carried over")
	}
	if _, ok := m["systemPrompt"]; ok {
		t.Error("string systemPrompt carried over")
	}
	if th := m["theme"].(map[string]any); th["selection"] != "teal" {
		t.Errorf("kept theme value lost: %v", th)
	}
	got := strings.Join(w.Dropped(), ",")
	if got != "modelConfig.broken,systemPrompt" {
		t.Errorf("dropped = %q", got)
	}
}

func TestRepairDefaultThemeNotBroughtBack(t *testing.T) {
	w := repairWizard(t, brokenFile)
	w.wire, w.baseURL, w.keySource, w.modelName, w.ctxWindow, w.configName = "openai", "http://l", "none", "q", 8000, "local"
	w.step = wizardStepConfirm
	w.buildStep()
	pressEnter(w, 1)
	if _, ok := readSaved(t, w)["theme"]; ok {
		t.Error("theme brought back although the default was chosen")
	}
}

func TestRepairNonJSONFile(t *testing.T) {
	w := repairWizard(t, "{not json")
	if strings.Contains(rendered(w), "Keep current") {
		t.Error("current values offered from a non-JSON file")
	}
	w.wire, w.baseURL, w.keySource, w.modelName, w.ctxWindow, w.configName = "anthropic", "http://x", "none", "m", 8000, "c"
	w.step = wizardStepConfirm
	w.buildStep()
	pressEnter(w, 1)
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("save failed: %s", w.errMsg)
	}
	if len(w.Dropped()) != 0 {
		t.Errorf("dropped = %v", w.Dropped())
	}
	if m := readSaved(t, w); m["defaultModel"] != "c" {
		t.Errorf("saved = %v", m)
	}
}

func TestRepairCancelCallsOnCancel(t *testing.T) {
	m := New(NewFrontend(), "sess")
	cancelled := false
	m.ShowStartupWizard(WizardOptions{Path: filepath.Join(t.TempDir(), "s.json")}, nil, func() { cancelled = true })
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !cancelled {
		t.Error("onCancel not called")
	}
	if m.activeModal != nil {
		t.Error("modal still open after cancel")
	}
}

func TestStartupWizardPassesDropped(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "settings.json")
	m := New(NewFrontend(), "sess")
	var gotDropped []string
	gotPath := ""
	m.ShowStartupWizard(WizardOptions{
		Path:    out,
		Current: currentObj(t, `{"autoCompactMode": "bogus"}`),
		Repair:  &WizardRepair{LoadErr: errors.New("x"), BackupPath: out + ".bak"},
	}, func(p string, d []string) { gotPath, gotDropped = p, d }, nil)
	w := m.activeModal.(*ConfigWizard)
	w.wire, w.baseURL, w.keySource, w.modelName, w.ctxWindow, w.configName = "anthropic", "http://x", "none", "m", 8000, "c"
	w.step = wizardStepConfirm
	w.buildStep()
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if gotPath != out || strings.Join(gotDropped, ",") != "autoCompactMode" {
		t.Errorf("onSave(%q, %v)", gotPath, gotDropped)
	}
}
