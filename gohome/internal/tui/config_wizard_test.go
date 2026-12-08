package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func TestConfigWizard_InitialStep(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	if w.step != wizardStepWire {
		t.Errorf("initial step: got %s, want %s", w.step, wizardStepWire)
	}
}

func TestConfigWizard_Render_ShowsWireOptions(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	lines := w.Render(80)
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "anthropic") {
		t.Error("expected 'anthropic' option in wire step")
	}
	if !strings.Contains(joined, "openai") {
		t.Error("expected 'openai' option in wire step")
	}
}

func TestConfigWizard_FullFlow(t *testing.T) {
	dir := t.TempDir()
	outPath := dir + "/settings.json"

	var savedPath string
	w := NewConfigWizard(WizardOptions{}, func() {}, func(path string) { savedPath = path })
	w.outputPath = outPath

	// Step 1: select wire = anthropic (first item, press Enter)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepBaseURL {
		t.Fatalf("after wire select: step = %s, want %s", w.step, wizardStepBaseURL)
	}

	// Step 2: type base URL + Enter
	for _, r := range "https://api.anthropic.com" {
		w.HandleInput(tuitest.Text(string(r)))
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepKeySource {
		t.Fatalf("after base URL: step = %s, want %s", w.step, wizardStepKeySource)
	}

	// Step 3: select "Environment variable" (first item)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepKeyValue {
		t.Fatalf("after key source: step = %s, want %s", w.step, wizardStepKeyValue)
	}

	// Step 4: type env var name + Enter
	for _, r := range "ANTHROPIC_API_KEY" {
		w.HandleInput(tuitest.Text(string(r)))
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepModelName {
		t.Fatalf("after key value: step = %s, want %s", w.step, wizardStepModelName)
	}

	// Step 5: type model name + Enter
	for _, r := range "claude-sonnet-4-20250514" {
		w.HandleInput(tuitest.Text(string(r)))
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepContextWindow {
		t.Fatalf("after model name: step = %s, want %s", w.step, wizardStepContextWindow)
	}

	// Step 6: context window. Text is rejected; a number moves on.
	for _, r := range "big" {
		w.HandleInput(tuitest.Text(string(r)))
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepContextWindow || w.errMsg == "" {
		t.Fatalf("non-number context window: step = %s errMsg = %q, want to stay with an error", w.step, w.errMsg)
	}
	w.textBuf = ""
	for _, r := range "200000" {
		w.HandleInput(tuitest.Text(string(r)))
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepMaxTokens {
		t.Fatalf("after context window: step = %s, want %s", w.step, wizardStepMaxTokens)
	}
	// Max tokens default, thinking adaptive, reasoning not set, prompt cache off.
	pressEnter(w, 4)
	if w.step != wizardStepConfigName {
		t.Fatalf("after model options: step = %s, want %s", w.step, wizardStepConfigName)
	}

	// Step 7: type config name + Enter
	for _, r := range "claude" {
		w.HandleInput(tuitest.Text(string(r)))
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepSudoCache {
		t.Fatalf("after config name: step = %s, want %s", w.step, wizardStepSudoCache)
	}

	// Sudo cache No, web search off, no extra prompt, both theme defaults.
	pressEnter(w, 5)
	if w.step != wizardStepConfirm {
		t.Fatalf("after sudo cache: step = %s, want %s", w.step, wizardStepConfirm)
	}
	if !strings.Contains(w.summaryText(), "Sudo cache:   off") {
		t.Errorf("summary missing default sudo cache line:\n%s", w.summaryText())
	}

	// Step 8: confirm (select "Save", first item)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Verify file was written
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var s config.Settings
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if s.DefaultModel != "claude" {
		t.Errorf("defaultModel: got %q, want claude", s.DefaultModel)
	}
	mc, ok := s.ModelConfig["claude"]
	if !ok {
		t.Fatal("expected model config 'claude' to exist")
	}
	if mc.Wire != config.WireAnthropic {
		t.Errorf("wire: got %q, want anthropic", mc.Wire)
	}
	if mc.ContextWindow != 200000 {
		t.Errorf("contextWindow: got %d, want 200000", mc.ContextWindow)
	}
	if mc.APIKeyEnv != "ANTHROPIC_API_KEY" {
		t.Errorf("apiKeyEnv: got %q, want ANTHROPIC_API_KEY", mc.APIKeyEnv)
	}
	if s.CacheSudoPassword {
		t.Error("cacheSudoPassword: got true, want false (default No)")
	}
	if savedPath != outPath {
		t.Errorf("onSave path: got %q, want %q", savedPath, outPath)
	}
}

func TestConfigWizard_SudoCacheYes(t *testing.T) {
	dir := t.TempDir()
	outPath := dir + "/settings.json"
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.outputPath = outPath
	w.wire, w.baseURL, w.keySource, w.keyValue = "anthropic", "http://x", "env", "K"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepSudoCache
	w.buildStep()

	if joined := StripAnsi(strings.Join(w.Render(80), "\n")); !strings.Contains(joined, "Cache sudo password") {
		t.Fatalf("missing prompt:\n%s", joined)
	}

	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})  // move to "Yes"
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // select
	pressEnter(w, 4)                                   // web search, prompt, theme x2
	if !strings.Contains(w.summaryText(), "Sudo cache:   on") {
		t.Errorf("summary missing sudo cache line:\n%s", w.summaryText())
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // Save

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var s config.Settings
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !s.CacheSudoPassword {
		t.Error("cacheSudoPassword: got false, want true")
	}
}

func TestConfigWizard_SudoCacheEscGoesBackToConfigName(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.outputPath = t.TempDir() + "/settings.json"
	w.step = wizardStepSudoCache
	w.buildStep()
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if w.step != wizardStepConfigName {
		t.Errorf("step = %s, want %s", w.step, wizardStepConfigName)
	}
}

func TestConfigWizard_ConfirmEscGoesBackToTheme(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.outputPath = t.TempDir() + "/settings.json"
	w.step = wizardStepConfirm
	w.buildStep()
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if w.step != wizardStepThemeInlineCode {
		t.Errorf("step = %s, want %s", w.step, wizardStepThemeInlineCode)
	}
}

func TestConfigWizard_EscGoesBack(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	// Advance to step 2
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepBaseURL {
		t.Fatalf("expected step %s, got %s", wizardStepBaseURL, w.step)
	}
	// Press Esc to go back
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if w.step != wizardStepWire {
		t.Errorf("expected step %s after Esc, got %s", wizardStepWire, w.step)
	}
}

func TestConfigWizard_EscOnFirstStepCancels(t *testing.T) {
	cancelled := false
	w := NewConfigWizard(WizardOptions{}, func() { cancelled = true }, func(string) {})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !cancelled {
		t.Fatal("expected Esc on first step to cancel wizard")
	}
}

func TestConfigWizard_NullBytesStripped(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	// Advance past wire selection to a text input step
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepBaseURL {
		t.Fatalf("expected step %s, got %s", wizardStepBaseURL, w.step)
	}
	// Simulate a Windows paste with null bytes interleaved (UTF-16LE artifact)
	w.HandlePaste("\x00\x00\x00http")
	if w.textBuf != "http" {
		t.Errorf("expected %q, got %q", "http", w.textBuf)
	}
}

func TestConfigWizard_CancelOnConfirmStep(t *testing.T) {
	cancelled := false
	w := NewConfigWizard(WizardOptions{}, func() { cancelled = true }, func(string) {})
	// Fast-forward to confirm step
	w.step = wizardStepConfirm
	w.rebuildConfirmStep()
	// Select "Cancel" (second item)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !cancelled {
		t.Fatal("expected Cancel on confirm step to cancel wizard")
	}
}

func wizardAtConfirm(outPath string) *ConfigWizard {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.outputPath = outPath
	w.wire, w.baseURL, w.keySource, w.keyValue = "anthropic", "http://x", "literal", "secret"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepConfirm
	w.buildStep()
	return w
}

func TestConfigWizard_SaveWritesOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	outPath := filepath.Join(t.TempDir(), "newdir", "settings.json")
	w := wizardAtConfirm(outPath)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // Save
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %s, want %s", w.step, wizardStepDenylistOffer)
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // denylist yes

	for path, want := range map[string]os.FileMode{
		outPath: 0o600,
		filepath.Join(filepath.Dir(outPath), "denylist.json"): 0o600,
		filepath.Dir(outPath): 0o700,
	} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s mode = %o, want %o", path, got, want)
		}
	}
}

func TestConfigWizard_SaveKeepsExistingFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	outPath := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(outPath, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := wizardAtConfirm(outPath)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	fi, err := os.Stat(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o644 {
		t.Errorf("mode = %o, want 644 (unchanged)", got)
	}
}

func TestConfigWizard_SaveFailureStaysAndShowsError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := false
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) { saved = true })
	w.outputPath = filepath.Join(blocker, "settings.json") // parent is a file
	w.wire, w.baseURL, w.keySource, w.keyValue = "anthropic", "http://x", "env", "K"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepConfirm
	w.buildStep()

	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // Save
	if w.step != wizardStepConfirm {
		t.Fatalf("step = %s, want to stay on %s", w.step, wizardStepConfirm)
	}
	if saved {
		t.Error("onSave called despite failed save")
	}
	joined := StripAnsi(strings.Join(w.Render(80), "\n"))
	if !strings.Contains(joined, "Save failed") {
		t.Errorf("render missing error:\n%s", joined)
	}
}

func TestConfigWizard_DenylistFailureStaysAndShowsError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.outputPath = filepath.Join(blocker, "settings.json")
	w.step = wizardStepDenylistOffer
	w.buildStep()

	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // yes
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %s, want to stay on %s", w.step, wizardStepDenylistOffer)
	}
	joined := StripAnsi(strings.Join(w.Render(80), "\n"))
	if !strings.Contains(joined, "Denylist setup failed") {
		t.Errorf("render missing error:\n%s", joined)
	}
}

func TestConfigWizard_DenylistUsesBuiltInPatterns(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "settings.json")
	w := wizardAtConfirm(outPath)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // Save
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // denylist yes

	data, err := os.ReadFile(filepath.Join(filepath.Dir(outPath), "denylist.json"))
	if err != nil {
		t.Fatalf("read denylist: %v", err)
	}
	var df guard.DenylistFile
	if err := json.Unmarshal(data, &df); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !reflect.DeepEqual(df.Shell, guard.DefaultDenyPatterns) {
		t.Errorf("wizard denylist = %v, want built-in %v", df.Shell, guard.DefaultDenyPatterns)
	}
}

func TestStartupWizard_ShowsDenylistOfferAfterSave(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	m := New(NewFrontend(), "sess")
	var savedPath string
	m.ShowStartupWizard(WizardOptions{}, func(p string, _ []string) { savedPath = p }, nil)
	w, ok := m.activeModal.(*ConfigWizard)
	if !ok {
		t.Fatalf("activeModal = %T, want *ConfigWizard", m.activeModal)
	}
	w.wire, w.baseURL, w.keySource, w.keyValue = "anthropic", "http://x", "literal", "secret"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepConfirm
	w.buildStep()

	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m.Update(enter) // Save
	if savedPath == "" {
		t.Fatal("onSave was not called")
	}
	if m.activeModal != w {
		t.Fatal("modal closed after save; denylist offer never shown")
	}
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %s, want denylist offer", w.step)
	}
	if !strings.Contains(strings.Join(w.Render(80), "\n"), "denylist") {
		t.Error("render does not show the denylist offer")
	}

	m.Update(enter) // Yes
	data, err := os.ReadFile(filepath.Join(home, ".gohome", "denylist.json"))
	if err != nil {
		t.Fatalf("denylist.json not written: %v", err)
	}
	if len(data) == 0 {
		t.Error("denylist.json is empty")
	}
	fi, _ := os.Stat(filepath.Join(home, ".gohome", "denylist.json"))
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("denylist.json mode = %o, want 600", got)
	}
	if m.activeModal != w {
		t.Fatal("modal closed before confirming the denylist write")
	}
	m.Update(enter) // Close
	if m.activeModal != nil {
		t.Error("modal should close after the denylist confirmation")
	}
}

func TestConfigWizard_DenylistShowsConfirmation(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "settings.json")
	closed := false
	w := NewConfigWizard(WizardOptions{}, func() { closed = true }, func(string) {})
	w.outputPath = outPath
	w.step = wizardStepDenylistOffer
	w.buildStep()

	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // yes
	if closed {
		t.Fatal("wizard closed without confirming the denylist write")
	}
	want := filepath.Join(filepath.Dir(outPath), "denylist.json")
	joined := StripAnsi(strings.Join(w.Render(200), "\n"))
	if !strings.Contains(joined, "Setup Wizard · Denylist") || !strings.Contains(joined, "Wrote "+want) {
		t.Errorf("render missing confirmation:\n%s", joined)
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !closed {
		t.Error("Enter on the confirmation should close the wizard")
	}
}

func TestConfigWizard_DenylistNoClosesWithoutConfirmation(t *testing.T) {
	closed := false
	w := NewConfigWizard(WizardOptions{}, func() { closed = true }, func(string) {})
	w.outputPath = filepath.Join(t.TempDir(), "settings.json")
	w.step = wizardStepDenylistOffer
	w.buildStep()
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // no
	if !closed {
		t.Error("choosing No should close the wizard")
	}
}

func TestConfigWizard_ErrorLineWraps(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.errMsg = "Save failed: open /a/very/long/path/that/does/not/fit/in/a/narrow/terminal/settings.json: not a directory"
	for _, line := range w.Render(30) {
		if VisualWidth(line) > 30 {
			t.Errorf("line wider than 30 columns: %q", line)
		}
	}
}

func TestConfigWizard_BackspaceRemovesRune(t *testing.T) {
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	w.HandleInput(tuitest.Text("café"))
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if w.textBuf != "caf" {
		t.Errorf("textBuf = %q, want %q", w.textBuf, "caf")
	}
}

// TestConfigWizard_SaveMergesExistingFile checks that saving from /config
// keeps other keys and model configs already in settings.json.
func TestConfigWizard_SaveMergesExistingFile(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "settings.json")
	existing := `{
  "modelConfig": {
    "old": {"wire": "openai", "baseURL": "http://old", "modelName": "old-m", "contextWindow": 8000}
  },
  "defaultModel": "old",
  "shellTimeoutMs": 5000,
  "webSearch": {"backend": "searxng", "baseURL": "http://s"},
  "futureKey": 7
}`
	if err := os.WriteFile(outPath, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	w := wizardAtConfirm(outPath)
	w.webSearch, w.webSearchURL = true, "http://s" // keep web search on
	w.buildStep()
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // Save
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %s, want %s (errMsg %q)", w.step, wizardStepDenylistOffer, w.errMsg)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var s config.Settings
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if old := s.ModelConfig["old"]; old.BaseURL != "http://old" || old.ContextWindow != 8000 {
		t.Errorf("old model config changed: %+v", old)
	}
	if _, ok := s.ModelConfig[w.configName]; !ok {
		t.Errorf("new model config %q missing: %v", w.configName, s.ModelConfig)
	}
	if s.DefaultModel != w.configName {
		t.Errorf("defaultModel = %q, want %q", s.DefaultModel, w.configName)
	}
	if s.ShellTimeoutMs != 5000 || s.WebSearch == nil || s.WebSearch.BaseURL != "http://s" {
		t.Errorf("other settings lost: shellTimeoutMs=%d webSearch=%+v", s.ShellTimeoutMs, s.WebSearch)
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)
	if string(raw["futureKey"]) != "7" {
		t.Errorf("unknown key futureKey lost: %s", data)
	}
}

func TestConfigWizard_SaveRefusesInvalidFile(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(outPath, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := wizardAtConfirm(outPath)
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // Save
	if w.step != wizardStepConfirm || !strings.Contains(w.errMsg, "Save failed") {
		t.Fatalf("step = %s errMsg = %q, want to stay on confirm with an error", w.step, w.errMsg)
	}
	data, _ := os.ReadFile(outPath)
	if string(data) != "{not json" {
		t.Errorf("invalid file was overwritten: %q", data)
	}
}

func TestConfigWizard_DenylistKeepsExistingPatterns(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "settings.json")
	dlPath := filepath.Join(filepath.Dir(outPath), "denylist.json")
	custom := "my-dangerous-cmd"
	seed, _ := json.Marshal(guard.DenylistFile{Shell: []string{custom, guard.DefaultDenyPatterns[0]}})
	if err := os.WriteFile(dlPath, seed, 0o600); err != nil {
		t.Fatal(err)
	}
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.outputPath = outPath
	w.step = wizardStepDenylistOffer
	w.buildStep()
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // yes

	data, err := os.ReadFile(dlPath)
	if err != nil {
		t.Fatal(err)
	}
	var df guard.DenylistFile
	if err := json.Unmarshal(data, &df); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := append([]string{custom}, guard.DefaultDenyPatterns...)
	if !reflect.DeepEqual(df.Shell, want) {
		t.Errorf("denylist = %v, want %v", df.Shell, want)
	}
}

// TestConfigWizard_NoKey picks "No key" at the key source step: the key
// value step is skipped, Esc goes back to the key source, and the saved
// model config has neither apiKey nor apiKeyEnv.
func TestConfigWizard_NoKey(t *testing.T) {
	outPath := t.TempDir() + "/settings.json"
	w := NewConfigWizard(WizardOptions{}, func() {}, func(string) {})
	w.outputPath = outPath
	typeLine := func(s string) {
		for _, r := range s {
			w.HandleInput(tuitest.Text(string(r)))
		}
		w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	}

	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown}) // openai
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	typeLine("http://127.0.0.1:8080/v1")
	if w.step != wizardStepKeySource {
		t.Fatalf("step = %s, want key source", w.step)
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown}) // no key
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if w.step != wizardStepModelName {
		t.Fatalf("after no key: step = %s, want model name", w.step)
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if w.step != wizardStepKeySource {
		t.Fatalf("Esc from model name: step = %s, want key source", w.step)
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	typeLine("qwen3")
	typeLine("32000")
	pressEnter(w, 3) // max tokens, reasoning effort, limit field
	typeLine("local")
	pressEnter(w, 5) // sudo, web search, prompt, theme x2
	if !strings.Contains(w.summaryText(), "API key:      none") {
		t.Errorf("summary does not say no key:\n%s", w.summaryText())
	}
	w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter}) // Save

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var s config.Settings
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	mc := s.ModelConfig["local"]
	if mc.ModelName != "qwen3" || mc.APIKey != "" || mc.APIKeyEnv != "" {
		t.Errorf("saved model config = %+v, want no key fields", mc)
	}
	if strings.Contains(string(data), "apiKey") {
		t.Errorf("settings file has a key field:\n%s", data)
	}
}

// pressEnter presses Enter n times, taking the first item of each list.
func pressEnter(w *ConfigWizard, n int) {
	for range n {
		w.HandleInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
}
