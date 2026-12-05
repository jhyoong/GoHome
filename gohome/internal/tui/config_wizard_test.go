package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

func TestConfigWizard_InitialStep(t *testing.T) {
	w := NewConfigWizard(func() {}, func(string) {})
	if w.step != wizardStepWire {
		t.Errorf("initial step: got %d, want %d", w.step, wizardStepWire)
	}
}

func TestConfigWizard_Render_ShowsWireOptions(t *testing.T) {
	w := NewConfigWizard(func() {}, func(string) {})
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
	w := NewConfigWizard(func() {}, func(path string) { savedPath = path })
	w.outputPath = outPath

	// Step 1: select wire = anthropic (first item, press Enter)
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepBaseURL {
		t.Fatalf("after wire select: step = %d, want %d", w.step, wizardStepBaseURL)
	}

	// Step 2: type base URL + Enter
	for _, r := range "https://api.anthropic.com" {
		w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepKeySource {
		t.Fatalf("after base URL: step = %d, want %d", w.step, wizardStepKeySource)
	}

	// Step 3: select "Environment variable" (first item)
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepKeyValue {
		t.Fatalf("after key source: step = %d, want %d", w.step, wizardStepKeyValue)
	}

	// Step 4: type env var name + Enter
	for _, r := range "ANTHROPIC_API_KEY" {
		w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepModelName {
		t.Fatalf("after key value: step = %d, want %d", w.step, wizardStepModelName)
	}

	// Step 5: type model name + Enter
	for _, r := range "claude-sonnet-4-20250514" {
		w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepContextWindow {
		t.Fatalf("after model name: step = %d, want %d", w.step, wizardStepContextWindow)
	}

	// Step 6: context window. Text is rejected; a number moves on.
	for _, r := range "big" {
		w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepContextWindow || w.errMsg == "" {
		t.Fatalf("non-number context window: step = %d errMsg = %q, want to stay with an error", w.step, w.errMsg)
	}
	w.textBuf = ""
	for _, r := range "200000" {
		w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepConfigName {
		t.Fatalf("after context window: step = %d, want %d", w.step, wizardStepConfigName)
	}

	// Step 7: type config name + Enter
	for _, r := range "claude" {
		w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepSudoCache {
		t.Fatalf("after config name: step = %d, want %d", w.step, wizardStepSudoCache)
	}

	// Step 7: sudo cache -- default "No" (first item)
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepConfirm {
		t.Fatalf("after sudo cache: step = %d, want %d", w.step, wizardStepConfirm)
	}
	if !strings.Contains(w.summaryText(), "Sudo cache:   off") {
		t.Errorf("summary missing default sudo cache line:\n%s", w.summaryText())
	}

	// Step 8: confirm (select "Save", first item)
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})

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
	w := NewConfigWizard(func() {}, func(string) {})
	w.outputPath = outPath
	w.wire, w.baseURL, w.keySource, w.keyValue = "anthropic", "http://x", "env", "K"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepSudoCache
	w.buildStep()

	if joined := StripAnsi(strings.Join(w.Render(80), "\n")); !strings.Contains(joined, "Cache sudo password") {
		t.Fatalf("missing prompt:\n%s", joined)
	}

	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown})  // move to "Yes"
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // select
	if !strings.Contains(w.summaryText(), "Sudo cache:   on") {
		t.Errorf("summary missing sudo cache line:\n%s", w.summaryText())
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // Save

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
	w := NewConfigWizard(func() {}, func(string) {})
	w.outputPath = t.TempDir() + "/settings.json"
	w.step = wizardStepSudoCache
	w.buildStep()
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEsc})
	if w.step != wizardStepConfigName {
		t.Errorf("step = %d, want %d", w.step, wizardStepConfigName)
	}
}

func TestConfigWizard_ConfirmEscGoesBackToSudoCache(t *testing.T) {
	w := NewConfigWizard(func() {}, func(string) {})
	w.outputPath = t.TempDir() + "/settings.json"
	w.step = wizardStepConfirm
	w.buildStep()
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEsc})
	if w.step != wizardStepSudoCache {
		t.Errorf("step = %d, want %d", w.step, wizardStepSudoCache)
	}
}

func TestConfigWizard_EscGoesBack(t *testing.T) {
	w := NewConfigWizard(func() {}, func(string) {})
	// Advance to step 2
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepBaseURL {
		t.Fatalf("expected step %d, got %d", wizardStepBaseURL, w.step)
	}
	// Press Esc to go back
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEsc})
	if w.step != wizardStepWire {
		t.Errorf("expected step %d after Esc, got %d", wizardStepWire, w.step)
	}
}

func TestConfigWizard_EscOnFirstStepCancels(t *testing.T) {
	cancelled := false
	w := NewConfigWizard(func() { cancelled = true }, func(string) {})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEsc})
	if !cancelled {
		t.Fatal("expected Esc on first step to cancel wizard")
	}
}

func TestConfigWizard_NullBytesStripped(t *testing.T) {
	w := NewConfigWizard(func() {}, func(string) {})
	// Advance past wire selection to a text input step
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepBaseURL {
		t.Fatalf("expected step %d, got %d", wizardStepBaseURL, w.step)
	}
	// Simulate a Windows paste with null bytes interleaved (UTF-16LE artifact)
	w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0, 0, 0, 'h', 't', 't', 'p'}})
	if w.textBuf != "http" {
		t.Errorf("expected %q, got %q", "http", w.textBuf)
	}
}

func TestConfigWizard_CancelOnConfirmStep(t *testing.T) {
	cancelled := false
	w := NewConfigWizard(func() { cancelled = true }, func(string) {})
	// Fast-forward to confirm step
	w.step = wizardStepConfirm
	w.rebuildConfirmStep()
	// Select "Cancel" (second item)
	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if !cancelled {
		t.Fatal("expected Cancel on confirm step to cancel wizard")
	}
}

func wizardAtConfirm(outPath string) *ConfigWizard {
	w := NewConfigWizard(func() {}, func(string) {})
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
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // Save
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %d, want %d", w.step, wizardStepDenylistOffer)
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // denylist yes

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
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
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
	w := NewConfigWizard(func() {}, func(string) { saved = true })
	w.outputPath = filepath.Join(blocker, "settings.json") // parent is a file
	w.wire, w.baseURL, w.keySource, w.keyValue = "anthropic", "http://x", "env", "K"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepConfirm
	w.buildStep()

	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // Save
	if w.step != wizardStepConfirm {
		t.Fatalf("step = %d, want to stay on %d", w.step, wizardStepConfirm)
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
	w := NewConfigWizard(func() {}, func(string) {})
	w.outputPath = filepath.Join(blocker, "settings.json")
	w.step = wizardStepDenylistOffer
	w.buildStep()

	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // yes
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %d, want to stay on %d", w.step, wizardStepDenylistOffer)
	}
	joined := StripAnsi(strings.Join(w.Render(80), "\n"))
	if !strings.Contains(joined, "Denylist setup failed") {
		t.Errorf("render missing error:\n%s", joined)
	}
}

func TestConfigWizard_DenylistUsesBuiltInPatterns(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "settings.json")
	w := wizardAtConfirm(outPath)
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // Save
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // denylist yes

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
	m.ShowStartupWizard(func(p string) { savedPath = p })
	w, ok := m.activeModal.(*ConfigWizard)
	if !ok {
		t.Fatalf("activeModal = %T, want *ConfigWizard", m.activeModal)
	}
	w.wire, w.baseURL, w.keySource, w.keyValue = "anthropic", "http://x", "literal", "secret"
	w.modelName, w.ctxWindow, w.configName = "m", 32000, "c"
	w.step = wizardStepConfirm
	w.buildStep()

	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m.Update(enter) // Save
	if savedPath == "" {
		t.Fatal("onSave was not called")
	}
	if m.activeModal != w {
		t.Fatal("modal closed after save; denylist offer never shown")
	}
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %d, want denylist offer", w.step)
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
	w := NewConfigWizard(func() { closed = true }, func(string) {})
	w.outputPath = outPath
	w.step = wizardStepDenylistOffer
	w.buildStep()

	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // yes
	if closed {
		t.Fatal("wizard closed without confirming the denylist write")
	}
	want := filepath.Join(filepath.Dir(outPath), "denylist.json")
	joined := StripAnsi(strings.Join(w.Render(200), "\n"))
	if !strings.Contains(joined, "step 11/11") || !strings.Contains(joined, "Wrote "+want) {
		t.Errorf("render missing confirmation:\n%s", joined)
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if !closed {
		t.Error("Enter on the confirmation should close the wizard")
	}
}

func TestConfigWizard_DenylistNoClosesWithoutConfirmation(t *testing.T) {
	closed := false
	w := NewConfigWizard(func() { closed = true }, func(string) {})
	w.outputPath = filepath.Join(t.TempDir(), "settings.json")
	w.step = wizardStepDenylistOffer
	w.buildStep()
	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // no
	if !closed {
		t.Error("choosing No should close the wizard")
	}
}

func TestConfigWizard_ErrorLineWraps(t *testing.T) {
	w := NewConfigWizard(func() {}, func(string) {})
	w.errMsg = "Save failed: open /a/very/long/path/that/does/not/fit/in/a/narrow/terminal/settings.json: not a directory"
	for _, line := range w.Render(30) {
		if VisualWidth(line) > 30 {
			t.Errorf("line wider than 30 columns: %q", line)
		}
	}
}

func TestConfigWizard_BackspaceRemovesRune(t *testing.T) {
	w := NewConfigWizard(func() {}, func(string) {})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("café")})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyBackspace})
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
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // Save
	if w.step != wizardStepDenylistOffer {
		t.Fatalf("step = %d, want %d (errMsg %q)", w.step, wizardStepDenylistOffer, w.errMsg)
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
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // Save
	if w.step != wizardStepConfirm || !strings.Contains(w.errMsg, "Save failed") {
		t.Fatalf("step = %d errMsg = %q, want to stay on confirm with an error", w.step, w.errMsg)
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
	w := NewConfigWizard(func() {}, func(string) {})
	w.outputPath = outPath
	w.step = wizardStepDenylistOffer
	w.buildStep()
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // yes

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
	w := NewConfigWizard(func() {}, func(string) {})
	w.outputPath = outPath
	typeLine := func(s string) {
		for _, r := range s {
			w.HandleInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	}

	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown}) // openai
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	typeLine("http://127.0.0.1:8080/v1")
	if w.step != wizardStepKeySource {
		t.Fatalf("step = %d, want key source", w.step)
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown}) // no key
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	if w.step != wizardStepModelName {
		t.Fatalf("after no key: step = %d, want model name", w.step)
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEsc})
	if w.step != wizardStepKeySource {
		t.Fatalf("Esc from model name: step = %d, want key source", w.step)
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyDown})
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter})
	typeLine("qwen3")
	typeLine("32000")
	typeLine("local")
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // sudo cache: No
	if !strings.Contains(w.summaryText(), "API key:      none") {
		t.Errorf("summary does not say no key:\n%s", w.summaryText())
	}
	w.HandleInput(tea.KeyMsg{Type: tea.KeyEnter}) // Save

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
